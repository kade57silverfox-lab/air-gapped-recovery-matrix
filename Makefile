BINARY := bin/controller
GO := go
PY := python3

.PHONY: build build-hw test test-python lint clean run tui webui-dev vendor-python

build:
	CGO_ENABLED=0 $(GO) build -o $(BINARY) ./cmd/controller
	@echo "built $(BINARY) (static, no runtime deps)"

# Build with real YubiKey/PIV hardware support (requires PC/SC dev libs
# and CGO). Use this for an actual field deployment binary.
build-hw:
	CGO_ENABLED=1 $(GO) build -tags hw -o $(BINARY) ./cmd/controller

test:
	$(GO) test ./... -v

test-python:
	$(PY) -m pytest scripts/tests -v

lint:
	$(GO) vet ./...
	gofmt -l .

clean:
	rm -rf bin/ tftproot/pxelinux.cfg

run: build
	sudo ./$(BINARY) serve --config configs/controller.yaml

tui: build
	./$(BINARY) tui

webui-dev:
	cd webui && npm install && npm run dev

# Pre-trip step: download Python wheels for fully offline installation
# in the field (no PyPI access assumed once on-site).
vendor-python:
	pip download -r scripts/requirements.txt -d vendor/python-wheels
