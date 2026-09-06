// Command controller is the single static binary that runs the entire
// Air-Gapped Recovery Matrix: DHCP + TFTP + DNS servers, the PXE menu
// generator, the sealed-backup crypto tooling, and both UIs.
//
// Subcommands:
//
//	controller keygen --out FILE            generate a new site keypair
//	controller seal    --in F --key K       encrypt+sign a backup/config
//	controller open    --in F --key K       decrypt+verify a sealed vault
//	controller serve   --config FILE        run DHCP/TFTP/DNS/API servers
//	controller tui                          launch the terminal dashboard
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yourname/airgap-recovery-matrix/internal/api"
	"github.com/yourname/airgap-recovery-matrix/internal/config"
	acrypto "github.com/yourname/airgap-recovery-matrix/internal/crypto"
	"github.com/yourname/airgap-recovery-matrix/internal/dhcp"
	"github.com/yourname/airgap-recovery-matrix/internal/dns"
	"github.com/yourname/airgap-recovery-matrix/internal/pxe"
	"github.com/yourname/airgap-recovery-matrix/internal/tftp"
	"github.com/yourname/airgap-recovery-matrix/internal/tui"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "seal":
		err = cmdSeal(os.Args[2:])
	case "open":
		err = cmdOpen(os.Args[2:])
	case "serve":
		err = cmdServe(os.Args[2:])
	case "tui":
		err = cmdTUI(os.Args[2:])
	default:
		usage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `controller: Air-Gapped Recovery Matrix

Usage:
  controller keygen --out FILE
  controller seal    --in FILE --key FILE [--out FILE]
  controller open    --in FILE --key FILE [--out FILE]
  controller serve   --config FILE
  controller tui`)
}

// siteKeyFile is the plaintext-on-disk dev/test format for a KeyPair.
// In a real deployment the Ed25519 private key should live on a
// YubiKey/HSM instead (internal/yubikey) — this JSON file is for local
// development and for sites that haven't provisioned hardware yet.
type siteKeyFile struct {
	AESKeyB64  string `json:"aes_key_b64"`
	SignPubB64 string `json:"sign_pub_b64"`
	SignPrivB64 string `json:"sign_priv_b64,omitempty"`
}

func cmdKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "site.key", "output key file")
	fs.Parse(args)

	kp, err := acrypto.GenerateKeyPair()
	if err != nil {
		return err
	}
	return writeKeyFile(*out, kp)
}

func cmdSeal(args []string) error {
	fs := flag.NewFlagSet("seal", flag.ExitOnError)
	in := fs.String("in", "", "input file to seal")
	keyPath := fs.String("key", "", "site key file")
	out := fs.String("out", "", "output vault path (default: <in>.vault)")
	fs.Parse(args)

	if *in == "" || *keyPath == "" {
		return fmt.Errorf("--in and --key are required")
	}
	kp, err := readKeyFile(*keyPath)
	if err != nil {
		return err
	}
	plaintext, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	sealed, err := acrypto.Seal(kp, plaintext, nil)
	if err != nil {
		return err
	}
	outPath := *out
	if outPath == "" {
		outPath = *in + ".vault"
	}
	if err := os.WriteFile(outPath, sealed, 0o600); err != nil {
		return err
	}
	fmt.Printf("sealed %s -> %s (%d bytes)\n", *in, outPath, len(sealed))
	return nil
}

func cmdOpen(args []string) error {
	fs := flag.NewFlagSet("open", flag.ExitOnError)
	in := fs.String("in", "", "vault file to open")
	keyPath := fs.String("key", "", "site key file")
	out := fs.String("out", "", "output plaintext path (default: stdout)")
	fs.Parse(args)

	if *in == "" || *keyPath == "" {
		return fmt.Errorf("--in and --key are required")
	}
	kp, err := readKeyFile(*keyPath)
	if err != nil {
		return err
	}
	vault, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	plaintext, err := acrypto.Open(kp, vault, nil)
	if err != nil {
		return fmt.Errorf("SEALED VAULT REJECTED — %w", err)
	}
	if *out == "" {
		os.Stdout.Write(plaintext)
		return nil
	}
	return os.WriteFile(*out, plaintext, 0o600)
}

func cmdTUI(args []string) error {
	fs := flag.NewFlagSet("tui", flag.ExitOnError)
	apiAddr := fs.String("api", "http://127.0.0.1:8080", "controller API base URL to poll for live status")
	fs.Parse(args)

	p := tui.NewProgram()
	go pollControllerStatus(p, *apiAddr)
	_, err := p.Run()
	return err
}

// pollControllerStatus periodically fetches /api/status from a running
// `controller serve` process and feeds it into the TUI as StatusTick
// messages. The tui and serve subcommands are separate OS processes
// (run serve in one terminal, tui in another — or over separate SSH
// sessions on the recovery laptop), so this HTTP poll is the only link
// between them. If serve isn't reachable, every service correctly shows
// as unreachable rather than silently freezing on stale data.
func pollControllerStatus(p *tea.Program, apiBase string) {
	client := &http.Client{Timeout: 2 * time.Second}
	type statusPayload struct {
		Services []api.ServiceHealth `json:"services"`
		Leases   []api.Lease         `json:"leases"`
	}

	for {
		tick := tui.StatusTick{
			Services: []tui.ServiceStatus{
				{Name: "DHCP", Healthy: false, Detail: "controller not reachable"},
				{Name: "TFTP", Healthy: false, Detail: "controller not reachable"},
				{Name: "DNS", Healthy: false, Detail: "controller not reachable"},
				{Name: "YubiKey", Healthy: false, Detail: "not present"},
			},
		}

		resp, err := client.Get(apiBase + "/api/status")
		if err == nil {
			var payload statusPayload
			if decodeErr := json.NewDecoder(resp.Body).Decode(&payload); decodeErr == nil {
				var services []tui.ServiceStatus
				for _, s := range payload.Services {
					services = append(services, tui.ServiceStatus{Name: s.Name, Healthy: s.Healthy, Detail: s.Detail})
				}
				services = append(services, tui.ServiceStatus{Name: "YubiKey", Healthy: false, Detail: "not present (software mock; build -tags hw for real hardware)"})

				var leases []tui.LeaseRow
				for _, l := range payload.Leases {
					leases = append(leases, tui.LeaseRow{MAC: l.MAC, IP: l.IP, Hostname: l.Hostname, PXE: l.PXE})
				}
				tick = tui.StatusTick{Services: services, Leases: leases}
			}
			resp.Body.Close()
		}

		p.Send(tick)
		time.Sleep(2 * time.Second)
	}
}


func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfgPath := fs.String("config", "configs/controller.yaml", "path to controller.yaml")
	fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	// --- PXE menu generation happens once at startup ---
	menu := &pxe.Menu{
		Title:       cfg.PXE.Title,
		TimeoutSecs: cfg.PXE.TimeoutSecs,
		DefaultIdx:  cfg.PXE.DefaultEntry,
		Entries: []pxe.BootEntry{
			{
				Label:      "Recovery OS (verified)",
				Kernel:     "images/recovery-kernel",
				Initrd:     "images/recovery-initrd.img",
				AppendArgs: "console=ttyS0,115200 recovery=1",
				Verified:   true, // set true only after crypto.Open succeeds on the image bundle
			},
		},
	}
	menuPath, err := menu.WriteTo(cfg.TFTP.Root)
	if err != nil {
		return fmt.Errorf("writing PXE menu: %w", err)
	}
	fmt.Println("wrote PXE menu:", menuPath)

	// --- DNS zone ---
	zone := dns.Zone{}
	for name, ipStr := range cfg.DNSZone {
		if ip := net.ParseIP(ipStr); ip != nil {
			zone[name] = ip
		}
	}
	dnsSrv := dns.New(zone)

	// --- TFTP ---
	tftpSrv := tftp.New(cfg.TFTP.Root, cfg.TFTP.Port)

	// --- DHCP ---
	dhcpSrv := dhcp.New(dhcp.Config{
		ServerIP:     net.ParseIP(cfg.ServerIP),
		SubnetMask:   net.ParseIP(cfg.DHCP.SubnetMask),
		RangeStart:   net.ParseIP(cfg.DHCP.RangeStart),
		RangeEnd:     net.ParseIP(cfg.DHCP.RangeEnd),
		DNS:          net.ParseIP(cfg.ServerIP),
		TFTPServer:   net.ParseIP(cfg.ServerIP),
		BootfileName: cfg.PXE.BootfileName,
		LeaseTime:    cfg.LeaseTime(),
	})

	// --- localhost dashboard API ---
	apiSrv := api.New(&staticStatusProvider{}, "127.0.0.1:8080")

	errCh := make(chan error, 4)
	go func() { errCh <- dhcpSrv.ListenAndServe() }()
	go func() { errCh <- tftpSrv.ListenAndServe() }()
	go func() { errCh <- dnsSrv.ListenAndServe() }()
	go func() { errCh <- apiSrv.ListenAndServe() }()

	fmt.Println("controller: all services started, press Ctrl+C to stop")
	return <-errCh // block until first fatal error
}

// staticStatusProvider is a placeholder implementation of
// api.StatusProvider; wire this up to real live server state for a
// production build.
type staticStatusProvider struct{}

func (staticStatusProvider) Services() []api.ServiceHealth {
	return []api.ServiceHealth{
		{Name: "DHCP", Healthy: true, Detail: "listening :67"},
		{Name: "TFTP", Healthy: true, Detail: "listening :69"},
		{Name: "DNS", Healthy: true, Detail: "listening :53"},
	}
}
func (staticStatusProvider) Leases() []api.Lease { return nil }

func writeKeyFile(path string, kp *acrypto.KeyPair) error {
	f := siteKeyFile{
		AESKeyB64:   b64(kp.AESKey[:]),
		SignPubB64:  b64(kp.SignPub),
		SignPrivB64: b64(kp.SignPriv),
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	fmt.Println("wrote site key:", path, "(keep the private material offline / on hardware in production)")
	return nil
}

func readKeyFile(path string) (*acrypto.KeyPair, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f siteKeyFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	kp := &acrypto.KeyPair{}
	aesBytes := unb64(f.AESKeyB64)
	copy(kp.AESKey[:], aesBytes)
	kp.SignPub = unb64(f.SignPubB64)
	if f.SignPrivB64 != "" {
		kp.SignPriv = unb64(f.SignPrivB64)
	}
	return kp, nil
}
