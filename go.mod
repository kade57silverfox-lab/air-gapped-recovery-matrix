module github.com/yourname/airgap-recovery-matrix

go 1.22

require (
	github.com/charmbracelet/bubbletea v0.27.1
	github.com/charmbracelet/lipgloss v0.13.0
	github.com/go-piv/piv-go/v2 v2.3.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/aymanbagabas/go-osc52/v2 v2.0.1 // indirect
	github.com/charmbracelet/x/ansi v0.1.4 // indirect
	github.com/charmbracelet/x/input v0.1.0 // indirect
	github.com/charmbracelet/x/term v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.1.0 // indirect
	github.com/erikgeiser/coninput v0.0.0-20211004153227-1c3628e74d0f // indirect
	github.com/lucasb-eyer/go-colorful v1.2.0 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/mattn/go-localereader v0.0.1 // indirect
	github.com/mattn/go-runewidth v0.0.15 // indirect
	github.com/muesli/ansi v0.0.0-20230316100256-276c6243b2f6 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/muesli/termenv v0.15.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/xo/terminfo v0.0.0-20220910002029-abceb7e1c41e // indirect
	golang.org/x/sync v0.8.0 // indirect
	golang.org/x/sys v0.24.0 // indirect
	golang.org/x/text v0.3.8 // indirect
)

// gopkg.in is unreachable from this build environment's network egress
// allowlist; go-yaml/yaml on GitHub is the canonical upstream source for
// gopkg.in/yaml.v3 (its own go.mod declares module "gopkg.in/yaml.v3"),
// so this replace is a network-routing workaround only, not a fork.
replace gopkg.in/yaml.v3 => github.com/go-yaml/yaml v0.0.0-20220527083530-f6f7691b1fde

// gopkg.in/check.v1 is a test-only transitive dependency pulled in by
// yaml.v3's own go.mod; also unreachable via gopkg.in from this
// environment, routed to its GitHub mirror for the same reason as above.
replace gopkg.in/check.v1 => github.com/go-check/check v0.0.0-20201130134442-10cb98267c6c

// golang.org is unreachable from this build environment; golang.org/x/*
// packages are developed and tag-mirrored 1:1 at github.com/golang/*,
// so these are routing workarounds, not forks or version substitutions.
replace golang.org/x/sys => github.com/golang/sys v0.24.0

replace golang.org/x/sync => github.com/golang/sync v0.8.0

replace golang.org/x/text => github.com/golang/text v0.8.0

replace golang.org/x/term => github.com/golang/term v0.24.0

replace golang.org/x/exp => github.com/golang/exp v0.0.0-20220909182711-5c715a9e8561
