.PHONY: build build-gpu test vet clean install

BINARY := fxxkmd5

build:
	CGO_ENABLED=0 go build -o $(BINARY) .

build-gpu:
	CGO_ENABLED=1 go build -o $(BINARY) .

test:
	CGO_ENABLED=0 go test -count=1 ./...

vet:
	go vet ./...

clean:
	rm -f $(BINARY)

install:
	CGO_ENABLED=0 go install .