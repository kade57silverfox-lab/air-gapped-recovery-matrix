// Package config loads and validates the controller's YAML configuration.
package config

import (
	"fmt"
	"net"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Controller struct {
	Interface string     `yaml:"interface"`
	ServerIP  string     `yaml:"server_ip"`
	DHCP      DHCPConfig `yaml:"dhcp"`
	TFTP      TFTPConfig `yaml:"tftp"`
	DNSZone   map[string]string `yaml:"dns_zone"`
	PXE       PXEConfig  `yaml:"pxe"`
	SiteKey   string     `yaml:"site_key_path"`
}

type DHCPConfig struct {
	RangeStart string `yaml:"range_start"`
	RangeEnd   string `yaml:"range_end"`
	SubnetMask string `yaml:"subnet_mask"`
	Router     string `yaml:"router,omitempty"`
	LeaseMins  int    `yaml:"lease_minutes"`
}

type TFTPConfig struct {
	Root string `yaml:"root"`
	Port int    `yaml:"port"`
}

type PXEConfig struct {
	Title        string `yaml:"title"`
	TimeoutSecs  int    `yaml:"timeout_secs"`
	DefaultEntry int    `yaml:"default_entry"`
	BootfileName string `yaml:"bootfile_name"`
}

func Load(path string) (*Controller, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: reading %s: %w", path, err)
	}
	var c Controller
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("config: parsing %s: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config: invalid %s: %w", path, err)
	}
	return &c, nil
}

func (c *Controller) validate() error {
	if net.ParseIP(c.ServerIP) == nil {
		return fmt.Errorf("server_ip %q is not a valid IP", c.ServerIP)
	}
	if net.ParseIP(c.DHCP.RangeStart) == nil || net.ParseIP(c.DHCP.RangeEnd) == nil {
		return fmt.Errorf("dhcp range_start/range_end must be valid IPs")
	}
	if net.ParseIP(c.DHCP.SubnetMask) == nil {
		return fmt.Errorf("dhcp subnet_mask must be a valid IP mask")
	}
	if c.TFTP.Root == "" {
		return fmt.Errorf("tftp.root must be set")
	}
	if c.PXE.BootfileName == "" {
		return fmt.Errorf("pxe.bootfile_name must be set")
	}
	return nil
}

func (c *Controller) LeaseTime() time.Duration {
	if c.DHCP.LeaseMins <= 0 {
		return 30 * time.Minute
	}
	return time.Duration(c.DHCP.LeaseMins) * time.Minute
}
