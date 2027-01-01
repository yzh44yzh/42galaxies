SAMPLE ?= samples/x-mass-song-2023.mid
OUTPUT ?= out.mp4
ANIMATION ?= default
AUDIO ?=
AUDIO_OFFSET ?= 0
AUDIO_FLAGS = $(if $(strip $(AUDIO)),--audio "$(AUDIO)" --audio-offset "$(AUDIO_OFFSET)")

.PHONY: build check check-style render prerender

build:
	go build -o 42galaxies ./cmd/42galaxies

check: check-style
	go vet ./...
	go test ./... -count=1

check-style:
	./bin/golangci-lint run ./...
	./bin/golangci-lint formatters

render: build
	./42galaxies "$(SAMPLE)" -o "$(OUTPUT)" --animation "$(ANIMATION)" $(AUDIO_FLAGS)

prerender: OUTPUT = preview.mp4
prerender: build
	./42galaxies "$(SAMPLE)" -o "$(OUTPUT)" --animation "$(ANIMATION)" $(AUDIO_FLAGS) \
		--prerender
