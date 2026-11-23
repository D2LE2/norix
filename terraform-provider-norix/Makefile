.PHONY: build test testacc install docs

build:
	go build -o bin/terraform-provider-norix .

test:
	go test ./internal/... -count=1

testacc:
	TF_ACC=1 go test ./internal/provider -run TestAcc -count=1 -timeout 20m -v

install: build
	mkdir -p "$(HOME)/.terraform.d/plugins/registry.terraform.io/xiron902224/norix/0.1.0/$$(go env GOOS)_$$(go env GOARCH)"
	cp bin/terraform-provider-norix "$(HOME)/.terraform.d/plugins/registry.terraform.io/xiron902224/norix/0.1.0/$$(go env GOOS)_$$(go env GOARCH)/"

docs:
	@echo "See README.md and docs/user/terraform.md — registry listing needs a dedicated terraform-provider-norix release + GPG."
