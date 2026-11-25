# Copyright 2022 José Luis Salvador Rufo
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

.DEFAULT_GOAL := build

URL = https://publisher.simplek8s.org/upload/simplek8s-init
GPG_FINGERPRINT = 33BAAC4BFB20C2327429730A9F16C69F2B9DD678
TAGS ?= dev

BUILD_VERSION ?= $(shell date --utc +%Y%m%d%H%M)
export BUILD_VERSION

NPROCS = $(shell grep -c 'processor' /proc/cpuinfo || printf 1)
MAKEFLAGS += -j$(NPROCS)

BUILD_DIR ?= $(shell pwd)/build
LDFLAGS=\
	-X main.Version=${BUILD_VERSION} \
	-extldflags=-static -w -s

BINARY_NAME=simplek8s-init
ARCHITECTURES=x86-64 arm64
BINARIES=$(foreach ARCH, ${ARCHITECTURES}, ${BUILD_DIR}/${BINARY_NAME}.${BUILD_VERSION}.${ARCH})
BINARIES_UPX=$(foreach BINARY, ${BINARIES}, ${BINARY}.upx)

## Location to install dependencies to
LOCALBIN ?= $(shell pwd)/bin
$(LOCALBIN):
	mkdir -p $(LOCALBIN)

## Tool Binaries
GOCYCLO ?= $(LOCALBIN)/gocyclo
MISSPELL ?= $(LOCALBIN)/misspell

## Tool Versions
GOCYCLO_VERSION ?= latest
MISSPELL_VERSION ?= latest

# Internal variables
SPACE := $() $()
COMMA := ,

##@ General

# The help target prints out all targets with their descriptions organized
# beneath their categories. The categories are represented by '##@' and the
# target descriptions by '##'. The awk command is responsible for reading the
# entire set of makefiles included in this invocation, looking for lines of the
# file as xyz: ## something, and then pretty-format the target and help. Then,
# if there's a line with ##@ something, that gets pretty-printed as a category.
# More info on the usage of ANSI control characters for terminal formatting:
# https://en.wikipedia.org/wiki/ANSI_escape_code#SGR_parameters
# More info on the awk command:
# http://linuxcommand.org/lc3_adv_awk.php

.PHONY: help
help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)


##@ Cleaning targets

.PHONY: clean
clean: ## Remove build directory.
	go clean ; \
	rm -rf "${BUILD_DIR}"

.PHONY: mrproper
mrproper: clean ## Remove all generated files.
	rm -rf "${LOCALBIN}"


##@ Build

.PHONY: _mkdir_build
_mkdir_build:
	mkdir -p "${BUILD_DIR}"

${BUILD_DIR}/cover.out: _mkdir_build
	go test \
		-covermode=count \
		-coverprofile "${BUILD_DIR}/cover.out" \
		$(shell go list ./... | grep -v /vendor/ | tr '\n' ' ')

${BUILD_DIR}/cover.txt: ${BUILD_DIR}/cover.out
	go tool cover -func="${BUILD_DIR}/cover.out" -o "${BUILD_DIR}/cover.txt"

${BUILD_DIR}/cover.html: ${BUILD_DIR}/cover.out
	go tool cover -html="${BUILD_DIR}/cover.out" -o "${BUILD_DIR}/cover.html"

.PHONY: cover
cover: ${BUILD_DIR}/cover.txt ${BUILD_DIR}/cover.html ## Generate coverture reports.

# -gcflags="all=-N -l"
%.x86-64: _mkdir_build
	GOOS=linux GOARCH=amd64 \
		go build \
			-trimpath \
			-ldflags="${LDFLAGS}" \
			-o $@ \
			./cmd/${BINARY_NAME}
	ln -sf $(notdir $@) $(subst .${BUILD_VERSION}.,.latest.,$@)

%.arm64: _mkdir_build
	GOOS=linux GOARCH=arm64 \
		go build \
			-trimpath \
			-ldflags="${LDFLAGS}" \
			-o $@ \
			./cmd/${BINARY_NAME}
	ln -sf $(notdir $@) $(subst .${BUILD_VERSION}.,.latest.,$@)

.PHONY: build
build: ${BINARIES} ## Build project binary.

# `all` cleans the build directory and builds into it. MAKEFLAGS enables
# parallel jobs globally, so keep these prerequisites strictly serial.
.NOTPARALLEL: all
.PHONY: all
all: clean test build ## Execute all tipical targets before publish.


##@ Test Dependencies

.PHONY: gocyclo
gocyclo: $(GOCYCLO) ## Download gocyclo locally if necessary.
$(GOCYCLO): $(LOCALBIN)
	test -s $(LOCALBIN)/gocyclo || GOBIN=$(LOCALBIN) go install github.com/fzipp/gocyclo/cmd/gocyclo@$(GOCYCLO_VERSION)

.PHONY: misspell
misspell: $(MISSPELL) ## Download misspell locally if necessary.
$(MISSPELL): $(LOCALBIN)
	test -s $(LOCALBIN)/misspell || GOBIN=$(LOCALBIN) go install github.com/client9/misspell/cmd/misspell@$(MISSPELL_VERSION)


##@ Test

.PHONY: cyclo
test-cyclo: gocyclo ## Run gocyclo against code.
	$(GOCYCLO) -over 15 .

.PHONY: test-misspell
test-misspell: misspell ## Run misspell against code.
	$(MISSPELL) -error cmd docs internal pkg LICENSE Makefile README.md

.PHONY: test-go
test-go: ## Test code.
	go test ./... -cover

.PHONY: test-vet
test-vet: ## Vet code.
	go vet ./...

.PHONY: test-fmt
test-fmt: ## Check gofmt.
	test -z "$$(gofmt -l cmd internal pkg)"

.PHONY: test
test: test-cyclo test-misspell test-vet test-fmt test-go ## Execute all tests.


##@ Release

%.upx: %
	rm -f $@
	upx --best --lzma --no-progress -o $@ $(patsubst %.upx,%,$@)

.PHONY: upx
upx: ${BINARIES_UPX} ## Compress project binaries with UPX.

.PHONY: publish
publish: ${BINARIES} ## Publish project binaries.
	$(foreach FILE, ${BINARIES}, \
		echo -n '{"filenames":["$(notdir ${FILE})","$(subst .${BUILD_VERSION}.,.latest.,$(notdir ${FILE}))"],"checksum":"'$(shell sha256sum "${FILE}" | cut -d" " -f1)'","tags":["$(subst ${SPACE},"${COMMA}",${TAGS})"]}' > "${FILE}.publish.json" ; \
		gpg --batch --yes --quiet --local-user "${GPG_FINGERPRINT}!" --sign --detach-sign --armor --output "${FILE}.publish.json.signature" "${FILE}.publish.json" ; \
		curl \
			-F "json=@${FILE}.publish.json" \
			-F "signature=@${FILE}.publish.json.signature" \
			-F "release=@${FILE}" \
			"${URL}" ; \
	)

.PHONY: publish_upx
publish_upx: ${BINARIES_UPX} ## Publish project UPX binaries.
	$(foreach FILE, ${BINARIES}, \
		echo -n '{"filenames":["$(notdir ${FILE})","$(subst .${BUILD_VERSION}.,.latest.,$(notdir ${FILE}))"],"checksum":"'$(shell sha256sum "${FILE}.upx" | cut -d" " -f1)'","tags":["$(subst ${SPACE},"${COMMA}",${TAGS})"]}' > "${FILE}.publish.json" ; \
		gpg --batch --yes --quiet --local-user "${GPG_FINGERPRINT}!" --sign --detach-sign --armor --output "${FILE}.publish.json.signature" "${FILE}.publish.json" ; \
		curl \
			-F "json=@${FILE}.publish.json" \
			-F "signature=@${FILE}.publish.json.signature" \
			-F "release=@${FILE}.upx" \
			"${URL}" ; \
	)
