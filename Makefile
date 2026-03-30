BINARY := local_exchange
VERSION := 0.1.0
LDFLAGS := -ldflags "-s -w -X main.version=$(VERSION)"

.PHONY: build run test clean cross

build:
	go build $(LDFLAGS) -o $(BINARY).exe .

run:
	go run . --shared-dir ./testdata --psk changeme123

test:
	go test ./... -v -race -count=1

clean:
	rm -f $(BINARY).exe $(BINARY)-*

cross: cross-windows cross-linux cross-darwin

cross-windows:
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(BINARY)-windows-amd64.exe .

cross-linux:
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(BINARY)-linux-amd64 .

cross-darwin:
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(BINARY)-darwin-arm64 .
