// Package golibraw is a simple Go wrapper for the LibRaw library
// (https://www.libraw.org/). It reads camera RAW files, exports them as PPM
// or extracts the embedded JPEG.
//
// Requirements: libraw installed with its pkg-config file (libraw.pc)
// and a C compiler (cgo).
package golibraw

/*
#cgo pkg-config: libraw
#include <stdlib.h>
#include <libraw/libraw.h>
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

// ImgMetadata contains some image data read by LibRaw.
//
// ShotTimestamp is computed by LibRaw by interpreting the EXIF time in the
// local time zone of the machine, so it depends on the computer's time zone.
// ShotDateTime is the shooting time as recorded by the camera, independent
// of the time zone.
//
// ISO, ShutterSpeed, Aperture and FocalLength are 0 when the camera did not
// record them. ShutterSpeed is in seconds, FocalLength in millimeters.
type ImgMetadata struct {
	Make          string
	Model         string
	Artist        string
	ISO           float32
	ShutterSpeed  float32
	Aperture      float32
	FocalLength   float32
	ShotTimestamp int64
	ShotDateTime  string
}

// Result is the result of decoding a RAW file
type Result struct {
	Image    *image.RGBA // 8 bits per channel image
	Metadata ImgMetadata
}

// checkErr converts a LibRaw error code into a Go error.
// Returns nil if the code is 0.
func checkErr(op string, code C.int) error {
	if code == 0 {
		return nil
	}
	return fmt.Errorf("libraw %s: %s", op, C.GoString(C.libraw_strerror(code)))
}

// openRaw initializes LibRaw and opens the given file.
// On error the processor is already closed and freed.
// The caller must call C.libraw_close on the returned processor.
func openRaw(path string) (*C.libraw_data_t, error) {
	p := C.libraw_init(0)
	if p == nil {
		return nil, errors.New("libraw: initialization failed")
	}

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	if err := checkErr("open_file", C.libraw_open_file(p, cpath)); err != nil {
		C.libraw_close(p)
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// ExportOption configures Export and ExportEmbeddedJPEG.
type ExportOption func(*exportConfig)

type exportConfig struct {
	overwrite bool
}

// WithOverwrite makes Export and ExportEmbeddedJPEG replace an existing output
// file instead of keeping it.
func WithOverwrite() ExportOption {
	return func(c *exportConfig) { c.overwrite = true }
}

func newExportConfig(opts []ExportOption) exportConfig {
	var cfg exportConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}

// outputExists reports whether outfile exists and must be kept. It is always
// false when overwriting is requested.
func outputExists(outfile string, cfg exportConfig) (bool, error) {
	if cfg.overwrite {
		return false, nil
	}
	_, err := os.Stat(outfile)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// ExportEmbeddedJPEG extracts the embedded JPEG from the RAW file and saves it
// in exportPath, as <file>_embedded.jpg. If the file already exists it is not
// extracted again and its path is returned, unless WithOverwrite is given.
func ExportEmbeddedJPEG(inputPath string, inputfile os.FileInfo, exportPath string, opts ...ExportOption) (string, error) {
	cfg := newExportConfig(opts)
	outfile := filepath.Join(exportPath, inputfile.Name()+"_embedded.jpg")
	infile := filepath.Join(inputPath, inputfile.Name())

	exists, err := outputExists(outfile, cfg)
	if err != nil {
		return "", err
	}
	if exists {
		return outfile, nil
	}

	p, err := openRaw(infile)
	if err != nil {
		return "", err
	}
	defer C.libraw_close(p)

	if err := checkErr("unpack_thumb", C.libraw_unpack_thumb(p)); err != nil {
		return "", fmt.Errorf("%s: %w", infile, err)
	}

	// write to a temporary name and rename on success, so no partial file
	// is ever left under the final name
	tmpfile := outfile + ".partial"
	ctmp := C.CString(tmpfile)
	defer C.free(unsafe.Pointer(ctmp))

	if err := checkErr("thumb_writer", C.libraw_dcraw_thumb_writer(p, ctmp)); err != nil {
		_ = os.Remove(tmpfile)
		return "", fmt.Errorf("%s: %w", infile, err)
	}
	if err := os.Rename(tmpfile, outfile); err != nil {
		_ = os.Remove(tmpfile)
		return "", err
	}
	return outfile, nil
}

// Result16 is the result of decoding a RAW file with 16 bits per channel.
type Result16 struct {
	Image    *image.RGBA64 // 16 bits per channel image
	Metadata ImgMetadata
}

// Raw2Image decodes the RAW file and returns the 8-bit RGBA image and the
// shooting metadata. Monochrome sensors are converted to RGBA.
func Raw2Image(infile string) (Result, error) {
	var res Result
	err := decodeRaw(infile, 8, func(p *C.libraw_data_t, mem *C.libraw_processed_image_t) error {
		img, err := buildRGBA(mem)
		if err != nil {
			return err
		}
		res = Result{Image: img, Metadata: readMetadata(p)}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// Raw2Image16 decodes the RAW file and returns the 16-bit RGBA image and the
// shooting metadata. Monochrome sensors are converted to RGBA.
func Raw2Image16(infile string) (Result16, error) {
	var res Result16
	err := decodeRaw(infile, 16, func(p *C.libraw_data_t, mem *C.libraw_processed_image_t) error {
		img, err := buildRGBA64(mem)
		if err != nil {
			return err
		}
		res = Result16{Image: img, Metadata: readMetadata(p)}
		return nil
	})
	if err != nil {
		return Result16{}, err
	}
	return res, nil
}

// decodeRaw opens, unpacks and processes the RAW file with the given output
// bit depth (8 or 16), then calls build with the processed image. The processed
// image is freed when decodeRaw returns, so build must copy what it keeps.
func decodeRaw(infile string, bps int, build func(p *C.libraw_data_t, mem *C.libraw_processed_image_t) error) error {
	p, err := openRaw(infile)
	if err != nil {
		return err
	}
	defer C.libraw_close(p)

	C.libraw_set_output_bps(p, C.int(bps))

	if err := checkErr("unpack", C.libraw_unpack(p)); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}
	if err := checkErr("dcraw_process", C.libraw_dcraw_process(p)); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}

	var errc C.int
	mem := C.libraw_dcraw_make_mem_image(p, &errc)
	if err := checkErr("make_mem_image", errc); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}
	if mem == nil {
		return fmt.Errorf("%s: libraw make_mem_image did not produce an image", infile)
	}
	defer C.libraw_dcraw_clear_mem(mem)

	if err := build(p, mem); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}
	return nil
}

// rawBytes returns a view of the pixel buffer of mem. It is valid only
// until mem is freed.
func rawBytes(mem *C.libraw_processed_image_t) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&mem.data[0])), int(mem.data_size))
}

func buildRGBA(mem *C.libraw_processed_image_t) (*image.RGBA, error) {
	return buildImage(int(mem.width), int(mem.height), int(mem.colors), int(mem.bits), rawBytes(mem))
}

func buildRGBA64(mem *C.libraw_processed_image_t) (*image.RGBA64, error) {
	return buildImage16(int(mem.width), int(mem.height), int(mem.colors), int(mem.bits), rawBytes(mem))
}

// readMetadata reads the shooting metadata from the LibRaw processor.
func readMetadata(p *C.libraw_data_t) ImgMetadata {
	var md ImgMetadata

	if ip := C.libraw_get_iparams(p); ip != nil {
		md.Make = C.GoString(&ip.make[0])
		md.Model = C.GoString(&ip.model[0])
	}

	if other := C.libraw_get_imgother(p); other != nil {
		md.Artist = C.GoString(&other.artist[0])
		md.ISO = float32(other.iso_speed)
		md.ShutterSpeed = float32(other.shutter)
		md.Aperture = float32(other.aperture)
		md.FocalLength = float32(other.focal_len)
		md.ShotTimestamp = int64(other.timestamp)
		md.ShotDateTime = time.Unix(md.ShotTimestamp, 0).Format("2006-01-02T15:04:05")
	}
	return md
}

// checkDims validates the image size and the number of colors.
func checkDims(width, height, colors int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid image size: %dx%d", width, height)
	}
	if colors != 1 && colors != 3 {
		return fmt.Errorf("unsupported number of colors: %d", colors)
	}
	return nil
}

// buildImage builds an RGBA image from 8-bit pixels produced by LibRaw.
// Supports 1 (grayscale) or 3 (RGB) colors.
func buildImage(width, height, colors, bits int, data []byte) (*image.RGBA, error) {
	if err := checkDims(width, height, colors); err != nil {
		return nil, err
	}
	if bits != 8 {
		return nil, fmt.Errorf("expected 8 bits per channel, got %d", bits)
	}
	n := width * height
	if len(data) < n*colors {
		return nil, fmt.Errorf("image buffer too short: %d bytes, expected %d", len(data), n*colors)
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < n; i++ {
		if colors == 3 {
			img.Pix[4*i+0] = data[3*i+0]
			img.Pix[4*i+1] = data[3*i+1]
			img.Pix[4*i+2] = data[3*i+2]
		} else { // monochrome: same value for R, G and B
			g := data[i]
			img.Pix[4*i+0] = g
			img.Pix[4*i+1] = g
			img.Pix[4*i+2] = g
		}
		img.Pix[4*i+3] = 0xff
	}
	return img, nil
}

// buildImage16 builds an RGBA64 image from 16-bit pixels produced by LibRaw.
// Supports 1 (grayscale) or 3 (RGB) colors.
func buildImage16(width, height, colors, bits int, data []byte) (*image.RGBA64, error) {
	if err := checkDims(width, height, colors); err != nil {
		return nil, err
	}
	if bits != 16 {
		return nil, fmt.Errorf("expected 16 bits per channel, got %d", bits)
	}
	n := width * height
	if len(data) < n*colors*2 {
		return nil, fmt.Errorf("image buffer too short: %d bytes, expected %d", len(data), n*colors*2)
	}

	// LibRaw writes 16-bit samples in host byte order: read them as uint16
	samples := unsafe.Slice((*uint16)(unsafe.Pointer(&data[0])), n*colors)

	img := image.NewRGBA64(image.Rect(0, 0, width, height))
	for i := 0; i < n; i++ {
		var r, g, b uint16
		if colors == 3 {
			r, g, b = samples[3*i], samples[3*i+1], samples[3*i+2]
		} else { // monochrome: same value for R, G and B
			r = samples[i]
			g, b = r, r
		}
		o := 8 * i // image.RGBA64 stores each channel as big-endian uint16
		binary.BigEndian.PutUint16(img.Pix[o+0:], r)
		binary.BigEndian.PutUint16(img.Pix[o+2:], g)
		binary.BigEndian.PutUint16(img.Pix[o+4:], b)
		binary.BigEndian.PutUint16(img.Pix[o+6:], 0xffff)
	}
	return img, nil
}

// Export saves the decoded image as a PPM file in exportPath, as <file>.ppm.
// If the file already exists it is not exported again, unless WithOverwrite
// is given.
func Export(inputPath string, inputfile os.FileInfo, exportPath string, opts ...ExportOption) error {
	cfg := newExportConfig(opts)
	outfile := filepath.Join(exportPath, inputfile.Name()+".ppm")
	infile := filepath.Join(inputPath, inputfile.Name())

	exists, err := outputExists(outfile, cfg)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	p, err := openRaw(infile)
	if err != nil {
		return err
	}
	defer C.libraw_close(p)

	if err := checkErr("unpack", C.libraw_unpack(p)); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}
	if err := checkErr("dcraw_process", C.libraw_dcraw_process(p)); err != nil {
		return fmt.Errorf("%s: %w", infile, err)
	}

	// write to a temporary name and rename on success
	tmpfile := outfile + ".partial"
	ctmp := C.CString(tmpfile)
	defer C.free(unsafe.Pointer(ctmp))

	if err := checkErr("ppm_writer", C.libraw_dcraw_ppm_tiff_writer(p, ctmp)); err != nil {
		_ = os.Remove(tmpfile)
		return fmt.Errorf("%s: %w", infile, err)
	}
	if err := os.Rename(tmpfile, outfile); err != nil {
		_ = os.Remove(tmpfile)
		return err
	}
	return nil
}
