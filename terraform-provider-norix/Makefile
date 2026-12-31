.PHONY: build test testacc install docs release

VERSION ?= 0.1.0
DOCS_TOOL = github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.24.0
PLUGINS = $(HOME)/.terraform.d/plugins/registry.terraform.io/D2LE2/norix/$(VERSION)/$$(go env GOOS)_$$(go env GOARCH)

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/terraform-provider-norix .

test:
	go test ./internal/... -count=1

testacc:
	TF_ACC=1 go test ./internal/provider -run TestAcc -count=1 -timeout 20m -v

install: build
	mkdir -p "$(PLUGINS)"
	cp bin/terraform-provider-norix "$(PLUGINS)/"

# Writes docs/ from the code and examples/. Needs terraform in the PATH. CI fails when docs/ is old.
docs:
	go run $(DOCS_TOOL) generate --provider-name norix --rendered-provider-name Norix

# The files that the Registry reads, in dist/, without the signature: make release VERSION=1.0.0
release:
	./release.sh "$(VERSION)"
