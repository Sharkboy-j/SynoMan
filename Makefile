export GOWORK=off
export CGO_ENABLED=0
export GOOS=linux

.PHONY: spk spk-all lint
spk:
	./build.sh

spk-all:
	PLATFORM=all ./build.sh

lint:
	@for arch in $$(awk '{print $$2}' platforms.txt | sort -u); do \
		echo "Lint linux/$$arch"; \
		GOARCH="$$arch" GOARM=7 golangci-lint run --config=.golangci.yml --tests=false ./... || exit 1; \
	done
	@for script in ui/*.js; do node --check "$$script" || exit 1; done
	@for script in scripts/*; do bash -n "$$script" || exit 1; done
	bash -n build.sh
