# PXE boot images go here

Place your recovery OS kernel/initrd bundle here (e.g.
`recovery-kernel`, `recovery-initrd.img`), then seal a manifest of
their checksums with `controller seal` before a field trip so
`internal/pxe` can mark the corresponding `BootEntry` as verified.

This directory is intentionally empty in the repository — boot images
are large, site-specific binary artifacts and don't belong in git
history. See docs/RUNBOOK.md, "Before you leave the office."
