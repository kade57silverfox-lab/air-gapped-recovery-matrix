package dhcp

import (
	"encoding/binary"
	"errors"
	"net"
)

// packet is a parsed BOOTP/DHCP frame (RFC 2131 section 2).
type packet struct {
	op      byte
	xid     [4]byte
	ciaddr  net.IP
	yiaddr  net.IP
	siaddr  net.IP
	giaddr  net.IP
	chaddr  []byte // hardware address, first 'hlen' bytes are valid
	options map[byte][]byte
}

const (
	minPacketLen = 240 // fixed BOOTP header (236) + magic cookie (4)
	magicCookie  = 0x63825363
)

func parsePacket(buf []byte) (*packet, error) {
	if len(buf) < minPacketLen {
		return nil, errors.New("dhcp: packet too short")
	}

	cookie := binary.BigEndian.Uint32(buf[236:240])
	if cookie != magicCookie {
		return nil, errors.New("dhcp: bad magic cookie")
	}

	hlen := buf[2]
	if hlen > 16 {
		hlen = 16
	}

	p := &packet{
		op:     buf[0],
		ciaddr: net.IP(buf[12:16]),
		yiaddr: net.IP(buf[16:20]),
		siaddr: net.IP(buf[20:24]),
		giaddr: net.IP(buf[24:28]),
		chaddr: append([]byte(nil), buf[28:28+hlen]...),
	}
	copy(p.xid[:], buf[4:8])

	opts, err := parseOptions(buf[240:])
	if err != nil {
		return nil, err
	}
	p.options = opts
	return p, nil
}

func parseOptions(buf []byte) (map[byte][]byte, error) {
	opts := make(map[byte][]byte)
	i := 0
	for i < len(buf) {
		code := buf[i]
		if code == optEnd {
			break
		}
		if code == 0 { // pad
			i++
			continue
		}
		if i+1 >= len(buf) {
			return nil, errors.New("dhcp: truncated option")
		}
		length := int(buf[i+1])
		start := i + 2
		end := start + length
		if end > len(buf) {
			return nil, errors.New("dhcp: option length overruns packet")
		}
		opts[code] = buf[start:end]
		i = end
	}
	return opts, nil
}

// newReplyFrame builds the fixed-size BOOTP header for a reply, copying
// the transaction ID and client hardware address from the request so
// the client can match the reply to its outstanding query.
func newReplyFrame(req *packet, yourIP, serverIP net.IP) []byte {
	frame := make([]byte, 240)
	frame[0] = opBootReply
	frame[1] = 1  // htype = ethernet
	frame[2] = 6  // hlen
	frame[3] = 0  // hops
	copy(frame[4:8], req.xid[:])
	// secs, flags left zero
	copy(frame[16:20], yourIP.To4())   // yiaddr
	copy(frame[20:24], serverIP.To4()) // siaddr
	copy(frame[28:28+len(req.chaddr)], req.chaddr)
	binary.BigEndian.PutUint32(frame[236:240], magicCookie)
	return frame
}

// encodeOptions appends TLV-encoded DHCP options plus the terminating
// END option to a partially-built reply frame.
func encodeOptions(frame []byte, opts map[byte][]byte) []byte {
	// Emit message-type first (cosmetic, some client stacks are picky).
	if v, ok := opts[optMsgType]; ok {
		frame = append(frame, optMsgType, byte(len(v)))
		frame = append(frame, v...)
		delete(opts, optMsgType)
	}
	for code, val := range opts {
		if len(val) > 255 {
			val = val[:255] // options can't exceed 255 bytes; callers should keep names short
		}
		frame = append(frame, code, byte(len(val)))
		frame = append(frame, val...)
	}
	frame = append(frame, optEnd)
	return frame
}
