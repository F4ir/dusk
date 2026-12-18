package main

import (
	"errors"
	"net"
	"strings"
	"time"
)

// Wake-on-LAN: een 'magisch pakket' (6x FF + 16x het MAC-adres) via UDP-broadcast.
// Werkt zonder admin. Het apparaat moet Wake-on-LAN aan hebben (BIOS + netwerkkaart).

func parseMAC(s string) (net.HardwareAddr, error) {
	s = strings.TrimSpace(s)
	clean := strings.NewReplacer("-", "", ":", "", ".", "", " ", "").Replace(s)
	if len(clean) != 12 {
		return nil, errors.New("geen geldig MAC-adres")
	}
	var b []string
	for i := 0; i < 12; i += 2 {
		b = append(b, clean[i:i+2])
	}
	hw, err := net.ParseMAC(strings.Join(b, ":"))
	if err != nil || len(hw) != 6 {
		return nil, errors.New("geen geldig MAC-adres")
	}
	return hw, nil
}

func magicPacket(hw net.HardwareAddr) []byte {
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, hw...)
	}
	return p
}

// wakeTargets: algemene broadcast, de broadcast van elk eigen netwerk, en (als bekend) het ip zelf + zijn /24.
func wakeTargets(ip string) []string {
	set := map[string]bool{"255.255.255.255": true}
	ifs, _ := net.Interfaces()
	for _, it := range ifs {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := it.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip4, mask := n.IP.To4(), net.IP(n.Mask).To4()
			if mask == nil {
				continue
			}
			bc := make(net.IP, 4)
			for i := range bc {
				bc[i] = ip4[i] | ^mask[i]
			}
			set[bc.String()] = true
		}
	}
	if t := net.ParseIP(strings.TrimSpace(ip)).To4(); t != nil {
		set[t.String()] = true
		set[net.IPv4(t[0], t[1], t[2], 255).String()] = true
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	return out
}

func sendWake(mac, ip string) (int, error) {
	hw, err := parseMAC(mac)
	if err != nil {
		return 0, err
	}
	pkt := magicPacket(hw)
	sent := 0
	for round := 0; round < 3; round++ { // drie keer, pakketjes kunnen kwijtraken
		for _, t := range wakeTargets(ip) {
			for _, port := range []string{"9", "7"} {
				c, err := net.Dial("udp4", net.JoinHostPort(t, port))
				if err != nil {
					continue
				}
				if _, err := c.Write(pkt); err == nil {
					sent++
				}
				c.Close()
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if sent == 0 {
		return 0, errors.New("versturen lukte niet (geen netwerk?)")
	}
	return sent, nil
}

// Wake stuurt een wekpakket naar een apparaat.
func (a *App) Wake(mac, ip string) error {
	_, err := sendWake(mac, ip)
	return err
}

// FormatMAC maakt van elke schrijfwijze AA-BB-CC-DD-EE-FF.
func (a *App) FormatMAC(mac string) string {
	hw, err := parseMAC(mac)
	if err != nil {
		return ""
	}
	return strings.ToUpper(strings.ReplaceAll(hw.String(), ":", "-"))
}

// pokeSubnet stuurt een klein pakketje naar elk adres in de eigen /24-netwerken,
// zodat Windows hun MAC-adres leert (komt dan in de ARP-tabel). Geen admin nodig.
func pokeSubnet() {
	ifs, _ := net.Interfaces()
	for _, it := range ifs {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := it.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			if ones, _ := n.Mask.Size(); ones < 22 {
				continue // te groot netwerk, niet alles langs
			}
			ip := n.IP.To4().Mask(n.Mask)
			size, _ := n.Mask.Size()
			total := 1 << (32 - size)
			for i := 1; i < total-1 && i < 1024; i++ {
				t := make(net.IP, 4)
				copy(t, ip)
				v := uint32(t[0])<<24 | uint32(t[1])<<16 | uint32(t[2])<<8 | uint32(t[3])
				v += uint32(i)
				t[0], t[1], t[2], t[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
				if c, err := net.Dial("udp4", net.JoinHostPort(t.String(), "9")); err == nil {
					c.Write([]byte{0})
					c.Close()
				}
			}
		}
	}
}

// reverseName: naam van een apparaat via de router (DNS), kort wachten.
func reverseName(ip string) string {
	type r struct{ n []string }
	ch := make(chan r, 1)
	go func() { n, _ := net.LookupAddr(ip); ch <- r{n} }()
	select {
	case x := <-ch:
		if len(x.n) > 0 {
			return strings.TrimSuffix(x.n[0], ".")
		}
	case <-time.After(700 * time.Millisecond):
	}
	return ""
}
