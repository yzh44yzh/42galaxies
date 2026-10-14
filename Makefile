SAMPLE ?= samples/x-mass-song-2023.mid
OUTPUT ?= out.mp4
ANIMATION ?= default

.PHONY: build render prerender

build:
	go build -o 42galaxies .

render: build
	./42galaxies "$(SAMPLE)" -o "$(OUTPUT)" --animation "$(ANIMATION)"

prerender: OUTPUT = preview.mp4
prerender: build
	./42galaxies "$(SAMPLE)" -o "$(OUTPUT)" --animation "$(ANIMATION)" --prerender
