.PHONY: all build build-windows build-windows-debug build-android-aar build-android-debug build-android-release test-android test test-windows windows-dev lint fmt clean tools check security tools-security

# Binary name
BINARY_NAME=my-own-vpn
VERSION?=dev

# Build flags
LDFLAGS=-s -w -X main.Version=$(VERSION)
# Windows-specific LDFLAGS to hide console window
LDFLAGS_WINDOWS=$(LDFLAGS) -H windowsgui

# Windows cross-compilation (CGO is required for Fyne UI and system tray)
WINDOWS_CC?=x86_64-w64-mingw32-gcc
WINDOWS_ENV=GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=$(WINDOWS_CC)
WINDOWS_DOWNLOADS?=$(shell win_home=$$(cmd.exe /C 'echo %USERPROFILE%' 2>/dev/null | tr -d '\r'); [ -n "$$win_home" ] && echo "$$(wslpath "$$win_home")/Downloads")

all: lint test build

build:
	go build -ldflags="$(LDFLAGS)" -o $(BINARY_NAME) ./cmd/my-own-vpn

build-windows:
	$(WINDOWS_ENV) go build -ldflags="$(LDFLAGS_WINDOWS)" -o $(BINARY_NAME).exe ./cmd/my-own-vpn

# Windows build with console window kept open for viewing debug logs
build-windows-debug:
	$(WINDOWS_ENV) go build -ldflags="$(LDFLAGS)" -o $(BINARY_NAME).exe ./cmd/my-own-vpn

# Android targets (requires JDK 17, Android SDK/NDK, gomobile, and Gradle; see docs/ANDROID_SETUP.md)
GRADLE?=gradle
ANDROID_API?=26

build-android-aar:
	mkdir -p android/app/libs
	PATH="$(shell go env GOROOT)/bin:$$PATH" GOTOOLCHAIN=local CGO_LDFLAGS="-Wl,-z,max-page-size=16384" gomobile bind -target=android/arm64,android/amd64 -androidapi $(ANDROID_API) -o android/app/libs/myownvpn.aar ./mobile

build-android-debug: build-android-aar
	cd android && $(GRADLE) assembleDebug

build-android-release: build-android-aar
	cd android && ANDROID_VERSION_NAME=$(VERSION) $(GRADLE) assembleRelease

test-android: build-android-aar
	cd android && $(GRADLE) testDebugUnitTest

test:
	go test -v -race ./...

# Run unit tests compiled as Windows binaries (executes on Windows host via WSL interop)
test-windows:
	$(WINDOWS_ENV) go test -v ./...

# Run Windows tests, build debug .exe (with console logs), and copy to Windows Downloads
windows-dev: test-windows build-windows-debug
	@if [ -z "$(WINDOWS_DOWNLOADS)" ] || [ ! -d "$(WINDOWS_DOWNLOADS)" ]; then \
		echo "Error: Could not find Windows Downloads directory ($(WINDOWS_DOWNLOADS))."; \
		echo "Pass WINDOWS_DOWNLOADS=/mnt/c/Users/<you>/Downloads to override."; \
		exit 1; \
	fi
	cp $(BINARY_NAME).exe "$(WINDOWS_DOWNLOADS)/$(BINARY_NAME).exe"
	@echo "Copied $(BINARY_NAME).exe to $(WINDOWS_DOWNLOADS)/$(BINARY_NAME).exe"

lint:
	golangci-lint run

fmt:
	gofmt -w .
	goimports -w .

clean:
	rm -f $(BINARY_NAME) $(BINARY_NAME).exe
	rm -rf dist/

# Install development tools
tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install golang.org/x/tools/cmd/goimports@latest

# Run all checks (useful before committing)
check: fmt lint test

# Security scanning
security:
	govulncheck ./...

# Install security tools
tools-security:
	go install golang.org/x/vuln/cmd/govulncheck@latest
	go install github.com/securego/gosec/v2/cmd/gosec@latest
