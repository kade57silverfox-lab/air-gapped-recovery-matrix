// Package tftp implements a read-only TFTP server (RFC 1350) — enough
// to serve PXE boot files (NBP images, kernel, initrd, boot menu config)
// to PXE ROMs on the recovery LAN. Write requests are rejected by design:
// this server only ever hands out files it already trusts, never accepts
// uploads from the network being recovered.
package tftp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	opRRQ   = 1
	opWRQ   = 2
	opDATA  = 3
	opACK   = 4
	opERROR = 5

	blockSize   = 512
	ackTimeout  = 3 * time.Second
	maxRetries  = 5
	errNotFound = 1
	errIllegal  = 4
)

// Server serves files rooted at Root over TFTP. Root should contain only
// vetted, signed-and-verified boot artifacts (see internal/pxe and
// internal/crypto) — never anything pulled live from an untrusted host.
type Server struct {
	Root string
	Port int
}

func New(root string, port int) *Server {
	if port == 0 {
		port = 69
	}
	return &Server{Root: root, Port: port}
}

func (s *Server) ListenAndServe() error {
	addr := &net.UDPAddr{Port: s.Port, IP: net.IPv4zero}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return fmt.Errorf("tftp: bind :%d: %w", s.Port, err)
	}
	defer conn.Close()

	log.Printf("tftp: serving %s on 0.0.0.0:%d (read-only)", s.Root, s.Port)

	buf := make([]byte, 1500)
	for {
		n, clientAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("tftp: read error: %w", err)
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		go s.handleRequest(pkt, clientAddr)
	}
}

func (s *Server) handleRequest(pkt []byte, clientAddr *net.UDPAddr) {
	if len(pkt) < 4 {
		return
	}
	opcode := binary.BigEndian.Uint16(pkt[0:2])

	switch opcode {
	case opRRQ:
		s.handleRRQ(pkt[2:], clientAddr)
	case opWRQ:
		s.reject(clientAddr, errIllegal, "write requests are disabled: this controller only serves pre-verified boot artifacts")
	default:
		s.reject(clientAddr, errIllegal, "unsupported opcode")
	}
}

func (s *Server) handleRRQ(body []byte, clientAddr *net.UDPAddr) {
	parts := strings.SplitN(string(body), "\x00", 3)
	if len(parts) < 2 {
		s.reject(clientAddr, errIllegal, "malformed RRQ")
		return
	}
	filename, mode := parts[0], strings.ToLower(parts[1])

	cleanPath := filepath.Clean(filename)
	if strings.Contains(cleanPath, "..") || filepath.IsAbs(cleanPath) {
		s.reject(clientAddr, errIllegal, "path traversal rejected")
		log.Printf("tftp: SECURITY: rejected suspicious path %q from %s", filename, clientAddr)
		return
	}
	fullPath := filepath.Join(s.Root, cleanPath)

	f, err := os.Open(fullPath)
	if err != nil {
		s.reject(clientAddr, errNotFound, "file not found")
		log.Printf("tftp: %s requested missing file %q", clientAddr, filename)
		return
	}
	defer f.Close()

	// Each transfer gets its own ephemeral socket, matching real TFTP
	// semantics (the data phase happens on a new port, not :69).
	dataConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		log.Printf("tftp: failed to open transfer socket: %v", err)
		return
	}
	defer dataConn.Close()

	log.Printf("tftp: RRQ %q (mode=%s) from %s -> serving on %s", filename, mode, clientAddr, dataConn.LocalAddr())
	s.sendFile(dataConn, clientAddr, f)
}

func (s *Server) sendFile(conn *net.UDPConn, client *net.UDPAddr, f *os.File) {
	buf := make([]byte, blockSize)
	block := uint16(1)

	for {
		n, err := f.Read(buf)
		if err != nil && n == 0 {
			break
		}
		if err := s.sendBlockWithRetry(conn, client, block, buf[:n]); err != nil {
			log.Printf("tftp: transfer to %s failed at block %d: %v", client, block, err)
			return
		}
		if n < blockSize {
			break // last block (short read signals EOF per RFC 1350)
		}
		block++
	}
}

func (s *Server) sendBlockWithRetry(conn *net.UDPConn, client *net.UDPAddr, block uint16, data []byte) error {
	pkt := make([]byte, 4+len(data))
	binary.BigEndian.PutUint16(pkt[0:2], opDATA)
	binary.BigEndian.PutUint16(pkt[2:4], block)
	copy(pkt[4:], data)

	ackBuf := make([]byte, 4)
	for attempt := 0; attempt < maxRetries; attempt++ {
		if _, err := conn.WriteToUDP(pkt, client); err != nil {
			return err
		}
		conn.SetReadDeadline(time.Now().Add(ackTimeout))
		n, from, err := conn.ReadFromUDP(ackBuf)
		if err != nil {
			continue // timeout -> retry
		}
		if from.String() != client.String() {
			continue
		}
		if n < 4 {
			continue
		}
		gotOp := binary.BigEndian.Uint16(ackBuf[0:2])
		gotBlock := binary.BigEndian.Uint16(ackBuf[2:4])
		if gotOp == opACK && gotBlock == block {
			return nil
		}
	}
	return errors.New("max retries exceeded waiting for ACK")
}

func (s *Server) reject(client *net.UDPAddr, code uint16, msg string) {
	conn, err := net.DialUDP("udp4", nil, client)
	if err != nil {
		return
	}
	defer conn.Close()

	pkt := make([]byte, 4+len(msg)+1)
	binary.BigEndian.PutUint16(pkt[0:2], opERROR)
	binary.BigEndian.PutUint16(pkt[2:4], code)
	copy(pkt[4:], msg)
	conn.Write(pkt)
}
