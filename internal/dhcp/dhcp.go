// Package dhcp implements a minimal, PXE-aware DHCP server sufficient to
// bootstrap bare-metal recovery on an isolated LAN segment. It handles
// the DISCOVER -> OFFER -> REQUEST -> ACK handshake (RFC 2131) and
// injects the PXE-specific options (66: TFTP server name, 67: bootfile
// name) that let a NIC's PXE ROM find our TFTP server (see internal/tftp).
//
// This is intentionally scoped to "enough to PXE boot a handful of
// recovery targets on a /24" — it is not a general-purpose DHCP server
// (no lease persistence across restarts, no DHCPINFORM/DHCPDECLINE
// handling, no relay-agent support). That scope is documented, not
// accidental: see docs/ARCHITECTURE.md.
package dhcp

import (
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"sync"
	"time"
)

const (
	dhcpServerPort = 67
	dhcpClientPort = 68

	opBootRequest = 1
	opBootReply   = 2

	msgTypeDiscover = 1
	msgTypeOffer    = 2
	msgTypeRequest  = 3
	msgTypeAck      = 5
	msgTypeNak      = 6

	optSubnetMask     = 1
	optRouter         = 3
	optDNS            = 6
	optRequestedIP    = 50
	optLeaseTime      = 51
	optMsgType        = 53
	optServerID       = 54
	optTFTPServerName = 66
	optBootfileName   = 67
	optVendorClassID  = 60
	optEnd            = 255
)

// Config describes the address pool and PXE parameters this DHCP
// server will hand out.
type Config struct {
	ServerIP     net.IP        // this controller's IP on the recovery LAN
	SubnetMask   net.IP        // e.g. 255.255.255.0
	RangeStart   net.IP        // first leasable address
	RangeEnd     net.IP        // last leasable address
	Router       net.IP        // usually the controller itself, or none for pure air-gap
	DNS          net.IP        // internal/dns server address (usually == ServerIP)
	TFTPServer   net.IP        // internal/tftp server address (usually == ServerIP)
	BootfileName string        // e.g. "pxelinux.0" or "ipxe.efi"
	LeaseTime    time.Duration // recovery leases are short-lived by design
}

// Server is a tiny in-memory DHCP server. Leases live only for the
// process lifetime — recovery sessions are short and re-provisioning
// on every controller restart is the *safer* default for this use case.
type Server struct {
	cfg    Config
	mu     sync.Mutex
	leases map[string]net.IP // MAC -> assigned IP
	nextIP net.IP
}

func New(cfg Config) *Server {
	return &Server{
		cfg:    cfg,
		leases: make(map[string]net.IP),
		nextIP: dup(cfg.RangeStart),
	}
}

// ListenAndServe binds UDP :67 and processes DHCP packets until ctx is done
// or an unrecoverable socket error occurs. Requires CAP_NET_BIND_SERVICE
// (or root) since it binds a privileged port.
func (s *Server) ListenAndServe() error {
	addr := &net.UDPAddr{Port: dhcpServerPort, IP: net.IPv4zero}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return fmt.Errorf("dhcp: bind :%d: %w (try running as root/CAP_NET_BIND_SERVICE)", dhcpServerPort, err)
	}
	defer conn.Close()

	log.Printf("dhcp: listening on 0.0.0.0:%d, pool %s-%s, bootfile=%s",
		dhcpServerPort, s.cfg.RangeStart, s.cfg.RangeEnd, s.cfg.BootfileName)

	buf := make([]byte, 1500)
	for {
		n, clientAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("dhcp: read error: %w", err)
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		go s.handlePacket(conn, pkt, clientAddr)
	}
}

func (s *Server) handlePacket(conn *net.UDPConn, pkt []byte, from *net.UDPAddr) {
	msg, err := parsePacket(pkt)
	if err != nil {
		log.Printf("dhcp: dropping malformed packet from %s: %v", from, err)
		return
	}
	if msg.op != opBootRequest {
		return
	}

	msgType := msg.options[optMsgType]
	if len(msgType) == 0 {
		return
	}

	switch msgType[0] {
	case msgTypeDiscover:
		s.offer(conn, msg)
	case msgTypeRequest:
		s.ack(conn, msg)
	}
}

func (s *Server) offer(conn *net.UDPConn, req *packet) {
	ip := s.assignIP(macString(req.chaddr))
	reply := s.buildReply(req, msgTypeOffer, ip)
	s.broadcast(conn, reply)
	log.Printf("dhcp: OFFER %s -> %s (vendor-class=%q)", macString(req.chaddr), ip, req.options[optVendorClassID])
}

func (s *Server) ack(conn *net.UDPConn, req *packet) {
	mac := macString(req.chaddr)
	s.mu.Lock()
	ip, ok := s.leases[mac]
	s.mu.Unlock()
	if !ok {
		ip = s.assignIP(mac)
	}
	reply := s.buildReply(req, msgTypeAck, ip)
	s.broadcast(conn, reply)

	isPXE := looksLikePXEClient(req.options[optVendorClassID])
	log.Printf("dhcp: ACK %s -> %s (pxe-client=%v)", mac, ip, isPXE)
}

func (s *Server) assignIP(mac string) net.IP {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip, ok := s.leases[mac]; ok {
		return ip
	}
	assigned := dup(s.nextIP)
	s.leases[mac] = assigned
	incrementIP(s.nextIP)
	return assigned
}

// buildReply constructs a DHCP OFFER/ACK, including the PXE options
// (66/67) that tell the client's PXE ROM where to fetch its boot file.
func (s *Server) buildReply(req *packet, msgType byte, yourIP net.IP) []byte {
	reply := newReplyFrame(req, yourIP, s.cfg.ServerIP)

	opts := map[byte][]byte{
		optMsgType:    {msgType},
		optServerID:   s.cfg.ServerIP.To4(),
		optSubnetMask: s.cfg.SubnetMask.To4(),
		optDNS:        s.cfg.DNS.To4(),
	}
	if s.cfg.Router != nil {
		opts[optRouter] = s.cfg.Router.To4()
	}
	leaseSecs := uint32(s.cfg.LeaseTime.Seconds())
	leaseBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(leaseBuf, leaseSecs)
	opts[optLeaseTime] = leaseBuf

	// PXE-critical options: without these the NIC's PXE ROM has no idea
	// where to send its TFTP RRQ or what file to ask for.
	opts[optTFTPServerName] = []byte(s.cfg.TFTPServer.String())
	opts[optBootfileName] = []byte(s.cfg.BootfileName + "\x00")

	return encodeOptions(reply, opts)
}

func (s *Server) broadcast(conn *net.UDPConn, frame []byte) {
	dst := &net.UDPAddr{IP: net.IPv4bcast, Port: dhcpClientPort}
	if _, err := conn.WriteToUDP(frame, dst); err != nil {
		log.Printf("dhcp: broadcast reply failed: %v", err)
	}
}

func looksLikePXEClient(vendorClass []byte) bool {
	// PXE clients identify with vendor class "PXEClient" per RFC 4578.
	s := string(vendorClass)
	return len(s) >= 9 && s[:9] == "PXEClient"
}

func dup(ip net.IP) net.IP {
	out := make(net.IP, len(ip))
	copy(out, ip)
	return out
}

func incrementIP(ip net.IP) {
	for i := len(ip) - 1; i >= 0; i-- {
		ip[i]++
		if ip[i] != 0 {
			return
		}
	}
}

func macString(mac []byte) string {
	return net.HardwareAddr(mac).String()
}
