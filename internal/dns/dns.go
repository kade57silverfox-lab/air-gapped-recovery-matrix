// Package dns implements a tiny authoritative DNS server for the
// recovery LAN. It resolves a fixed, operator-defined zone (e.g.
// "controller.recovery.local" -> the controller's own IP,
// "repo.recovery.local" -> a local package mirror) so recovery scripts
// and OS installers that expect DNS to exist don't fail outright on an
// air-gapped segment. It does NOT recurse or forward — there is nowhere
// to forward to, by design.
package dns

import (
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"strings"
)

const (
	dnsPort   = 53
	typeA     = 1
	classIN   = 1
	rcodeNXDM = 3
)

// Zone maps FQDNs (lowercase, no trailing behavior assumptions) to IPv4
// addresses. Populate this from configs/controller.yaml.
type Zone map[string]net.IP

type Server struct {
	Zone Zone
	Port int
}

func New(zone Zone) *Server {
	return &Server{Zone: zone, Port: dnsPort}
}

func (s *Server) ListenAndServe() error {
	port := s.Port
	if port == 0 {
		port = dnsPort
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port, IP: net.IPv4zero})
	if err != nil {
		return fmt.Errorf("dns: bind :%d: %w", port, err)
	}
	defer conn.Close()

	log.Printf("dns: authoritative server for %d records on 0.0.0.0:%d", len(s.Zone), port)

	buf := make([]byte, 512)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("dns: read error: %w", err)
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		go s.handleQuery(conn, pkt, addr)
	}
}

func (s *Server) handleQuery(conn *net.UDPConn, pkt []byte, addr *net.UDPAddr) {
	if len(pkt) < 12 {
		return
	}
	id := pkt[0:2]
	qdcount := binary.BigEndian.Uint16(pkt[4:6])
	if qdcount != 1 {
		return // only handle the common single-question case
	}

	name, qtype, offset, err := parseQuestion(pkt[12:])
	if err != nil {
		return
	}
	_ = offset

	ip, ok := s.Zone[strings.ToLower(name)]
	response := buildResponse(id, pkt[12:12+offset], qtype, ip, ok)
	conn.WriteToUDP(response, addr)

	if ok {
		log.Printf("dns: %s -> %s A? -> %s", addr, name, ip)
	} else {
		log.Printf("dns: %s -> %s A? -> NXDOMAIN (not in air-gapped zone)", addr, name)
	}
}

// parseQuestion decodes a DNS question section (labels + qtype + qclass)
// and returns the reassembled dotted name, the query type, and how many
// bytes the question occupied.
func parseQuestion(buf []byte) (name string, qtype uint16, consumed int, err error) {
	var labels []string
	i := 0
	for {
		if i >= len(buf) {
			return "", 0, 0, fmt.Errorf("dns: truncated question")
		}
		l := int(buf[i])
		if l == 0 {
			i++
			break
		}
		i++
		if i+l > len(buf) {
			return "", 0, 0, fmt.Errorf("dns: label overruns buffer")
		}
		labels = append(labels, string(buf[i:i+l]))
		i += l
	}
	if i+4 > len(buf) {
		return "", 0, 0, fmt.Errorf("dns: missing qtype/qclass")
	}
	qtype = binary.BigEndian.Uint16(buf[i : i+2])
	i += 4 // skip qtype + qclass
	return strings.Join(labels, "."), qtype, i, nil
}

func buildResponse(id []byte, question []byte, qtype uint16, ip net.IP, found bool) []byte {
	header := make([]byte, 12)
	copy(header[0:2], id)

	flags := uint16(0x8180) // QR=1 (response), AA=1 (authoritative), RD=1, RA=0
	if !found || qtype != typeA {
		flags = 0x8183 // set RCODE=3 NXDOMAIN
	}
	binary.BigEndian.PutUint16(header[2:4], flags)
	binary.BigEndian.PutUint16(header[4:6], 1) // QDCOUNT

	ancount := uint16(0)
	if found && qtype == typeA {
		ancount = 1
	}
	binary.BigEndian.PutUint16(header[6:8], ancount)
	// NSCOUNT, ARCOUNT left at 0

	out := append(header, question...)

	if ancount == 1 {
		// Answer: pointer to name (0xC00C = offset 12, start of question),
		// TYPE=A, CLASS=IN, TTL, RDLENGTH=4, RDATA=ip
		answer := []byte{0xC0, 0x0C, 0x00, typeA, 0x00, classIN}
		ttl := make([]byte, 4)
		binary.BigEndian.PutUint32(ttl, 60) // short TTL: recovery topology can change fast
		answer = append(answer, ttl...)
		answer = append(answer, 0x00, 0x04) // RDLENGTH
		answer = append(answer, ip.To4()...)
		out = append(out, answer...)
	}
	return out
}
