# golibraw

Simple Go wrapper for [LibRaw](https://www.libraw.org/), to read camera RAW
files, export them as PPM or extract the embedded JPEG.

## Requirements

- Go 1.22 or later (cgo enabled)
- LibRaw installed with its `libraw.pc` file for pkg-config
  (e.g. `apt install libraw-dev` on Debian/Ubuntu, `brew install libraw` on macOS)

## Installation

```sh
go get github.com/enricod/golibraw
```

## Usage

```go
res, err := golibraw.Raw2Image("/photos/IMG_0001.CR2")
if err != nil {
    log.Fatal(err)
}
fmt.Println(res.Image.Bounds(), res.Metadata.ShotDateTime)

// export as PPM to ./out/IMG_0001.CR2.ppm
info, _ := os.Stat("/photos/IMG_0001.CR2")
err = golibraw.Export("/photos", info, "./out")

// extract the embedded JPEG to ./out/IMG_0001.CR2_embedded.jpg
path, err := golibraw.ExportEmbeddedJPEG("/photos", info, "./out")
```

`Raw2Image` returns a `golibraw.Result` with the 8-bit RGBA image
(`Result.Image`) and the shooting metadata (`Result.Metadata`).
`Raw2Image16` does the same at 16 bits per channel, returning a
`golibraw.Result16` with a `*image.RGBA64`.

Supported inputs are images with 1 (grayscale) or 3 (RGB) colors. Other
color counts return an error.

`Export` and `ExportEmbeddedJPEG` do not export a file again if the output
file already exists. Pass `golibraw.WithOverwrite()` to replace it instead:

```go
err = golibraw.Export("/photos", info, "./out", golibraw.WithOverwrite())
```

## Tests

The tests need a sample RAW file, given with the `GOLIBRAW_TEST_RAW`
environment variable. Without it, the tests that use a real file are skipped.

```sh
GOLIBRAW_TEST_RAW=/path/to/photo.cr2 go test ./...
```

## License

See [LICENSE](LICENSE).
