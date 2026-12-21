export GOWORK=off
export CGO_ENABLED=0
export GOOS=linux
export GOARCH=amd64

.PHONY: spk lint
spk:
	./build.sh

lint:
	golangci-lint run --config=.golangci.yml --tests=false ./...
	@for script in ui/*.js; do node --check "$$script" || exit 1; done
	@for script in scripts/*; do bash -n "$$script" || exit 1; done
	bash -n build.sh
