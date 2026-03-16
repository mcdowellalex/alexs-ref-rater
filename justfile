set dotenv-load := true

app_name := "ref-analyser"
build_dir := "bin"

install:
	go mod tidy

build:
	mkdir -p {{build_dir}}
	go build -o {{build_dir}}/{{app_name}} .

test:
	go test ./...

start:
	go run .