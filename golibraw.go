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

// ExportEmbeddedJPEG extracts the embedded JPEG from the RAW file and saves it
// in exportPath, as <file>_embedded.jpg. If the file already exists it is not
// extracted again and its path is returned.
func ExportEmbeddedJPEG(inputPath string, inputfile os.FileInfo, exportPath string) (string, error) {
	outfile := filepath.Join(exportPath, inputfile.Name()+"_embedded.jpg")
	infile := filepath.Join(inputPath, inputfile.Name())

	if _, err := os.Stat(outfile); err == nil {
		return outfile, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}

	p, err := openRaw(infile)
	if err != nil {
		return "", err
	}
	defer C.libraw_close(p)

	if err := checkErr("unpack_thumb", C.libraw_unpack_thumb(p)); err != nil {
		return "", fmt.Errorf("%s: %w", infile, err)
	}

	coutfile := C.CString(outfile)
	defer C.free(unsafe.Pointer(coutfile))

	if err := checkErr("thumb_writer", C.libraw_dcraw_thumb_writer(p, coutfile)); err != nil {
		_ = os.Remove(outfile) // avoid partial files
		return "", fmt.Errorf("%s: %w", infile, err)
	}
	return outfile, nil
}

// Raw2Image decodes the RAW file and returns the 8-bit RGBA image and the
// shooting metadata. Monochrome sensors are converted to RGBA.
func Raw2Image(infile string) (Result, error) {
	p, err := openRaw(infile)
	if err != nil {
		return Result{}, err
	}
	defer C.libraw_close(p)

	if err := checkErr("unpack", C.libraw_unpack(p)); err != nil {
		return Result{}, fmt.Errorf("%s: %w", infile, err)
	}
	if err := checkErr("dcraw_process", C.libraw_dcraw_process(p)); err != nil {
		return Result{}, fmt.Errorf("%s: %w", infile, err)
	}

	var errc C.int
	mem := C.libraw_dcraw_make_mem_image(p, &errc)
	if err := checkErr("make_mem_image", errc); err != nil {
		return Result{}, fmt.Errorf("%s: %w", infile, err)
	}
	if mem == nil {
		return Result{}, fmt.Errorf("%s: libraw make_mem_image did not produce an image", infile)
	}
	defer C.libraw_dcraw_clear_mem(mem)

	width, height := int(mem.width), int(mem.height)
	colors, bits := int(mem.colors), int(mem.bits)
	// vista diretta sulla memoria C: buildImage copia i pixel nell'immagine Go
	// prima che clear_mem (differita) liberi il buffer
	data := unsafe.Slice((*byte)(unsafe.Pointer(&mem.data[0])), int(mem.data_size))

	img, err := buildImage(width, height, colors, bits, data)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", infile, err)
	}

	return Result{Image: img, Metadata: readMetadata(p)}, nil
}

// readMetadata legge i metadati di scatto dal processore LibRaw.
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

// buildImage builds an RGBA image from the pixels produced by LibRaw.
// Only 8 bits per channel are supported, with 1 (grayscale) or 3 (RGB) colors.
func buildImage(width, height, colors, bits int, data []byte) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid image size: %dx%d", width, height)
	}
	if bits != 8 {
		return nil, fmt.Errorf("unsupported bit depth: %d bits per channel", bits)
	}
	if colors != 1 && colors != 3 {
		return nil, fmt.Errorf("unsupported number of colors: %d", colors)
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

// Export saves the decoded image as a PPM file in exportPath, as <file>.ppm.
// If the file already exists it is not exported again.
func Export(inputPath string, inputfile os.FileInfo, exportPath string) error {
	outfile := filepath.Join(exportPath, inputfile.Name()+".ppm")
	infile := filepath.Join(inputPath, inputfile.Name())

	if _, err := os.Stat(outfile); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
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

	coutfile := C.CString(outfile)
	defer C.free(unsafe.Pointer(coutfile))

	if err := checkErr("ppm_writer", C.libraw_dcraw_ppm_tiff_writer(p, coutfile)); err != nil {
		_ = os.Remove(outfile) // avoid partial files
		return fmt.Errorf("%s: %w", infile, err)
	}
	return nil
}
