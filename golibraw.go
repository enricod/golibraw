// Package golibraw è un semplice wrapper Go per la libreria LibRaw
// (https://www.libraw.org/), che permette di leggere i file RAW delle
// fotocamere, esportarli come PPM o estrarne il JPEG incorporato.
//
// Requisiti: libraw installata con il file pkg-config (libraw.pc)
// e un compilatore C (cgo).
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

// ImgMetadata contiene alcuni dati relativi all'immagine letti da libraw
type ImgMetadata struct {
	ScattoTimestamp int64
	ScattoDataOra   string
}

// Result è il risultato della decodifica di un file RAW
type Result struct {
	Image    *image.RGBA // immagine a 8 bit per canale
	Metadata ImgMetadata
}

// checkErr converte un codice di errore di LibRaw in un error Go.
// Restituisce nil se il codice è 0.
func checkErr(op string, code C.int) error {
	if code == 0 {
		return nil
	}
	return fmt.Errorf("libraw %s: %s", op, C.GoString(C.libraw_strerror(code)))
}

// openRaw inizializza LibRaw e apre il file indicato.
// In caso di errore il processore viene già chiuso e liberato.
// Il chiamante deve chiamare C.libraw_close sul processore restituito.
func openRaw(path string) (*C.libraw_data_t, error) {
	p := C.libraw_init(0)
	if p == nil {
		return nil, errors.New("libraw: inizializzazione fallita")
	}

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	if err := checkErr("open_file", C.libraw_open_file(p, cpath)); err != nil {
		C.libraw_close(p)
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// ExportEmbeddedJPEG estrae il JPEG incorporato nel file RAW e lo salva in
// exportPath, con il nome <file>_embedded.jpg. Se il file esiste già non viene
// riestratto e viene restituito il suo percorso.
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
		_ = os.Remove(outfile) // evita file parziali
		return "", fmt.Errorf("%s: %w", infile, err)
	}
	return outfile, nil
}

// Raw2Image decodifica il file RAW e restituisce l'immagine RGBA a 8 bit
// e i metadati di scatto. I sensori monocromatici vengono convertiti in RGBA.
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
		return Result{}, fmt.Errorf("%s: libraw make_mem_image non ha prodotto un'immagine", infile)
	}
	defer C.libraw_dcraw_clear_mem(mem)

	width, height := int(mem.width), int(mem.height)
	colors, bits := int(mem.colors), int(mem.bits)
	data := C.GoBytes(unsafe.Pointer(&mem.data[0]), C.int(mem.data_size))

	img, err := buildImage(width, height, colors, bits, data)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", infile, err)
	}

	other := C.libraw_get_imgother(p)
	timestamp := int64(other.timestamp)
	dataScatto := time.Unix(timestamp, 0)

	return Result{
		Image: img,
		Metadata: ImgMetadata{
			ScattoTimestamp: timestamp,
			ScattoDataOra:   dataScatto.Format("2006-01-02T15:04:05"),
		},
	}, nil
}

// buildImage costruisce un'immagine RGBA dai pixel prodotti da LibRaw.
// Vengono supportati solo 8 bit per canale, con 1 (scala di grigi) o 3 (RGB) colori.
func buildImage(width, height, colors, bits int, data []byte) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("dimensioni immagine non valide: %dx%d", width, height)
	}
	if bits != 8 {
		return nil, fmt.Errorf("profondità non supportata: %d bit per canale", bits)
	}
	if colors != 1 && colors != 3 {
		return nil, fmt.Errorf("numero di colori non supportato: %d", colors)
	}
	n := width * height
	if len(data) < n*colors {
		return nil, fmt.Errorf("buffer immagine troppo corto: %d byte, attesi %d", len(data), n*colors)
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < n; i++ {
		if colors == 3 {
			img.Pix[4*i+0] = data[3*i+0]
			img.Pix[4*i+1] = data[3*i+1]
			img.Pix[4*i+2] = data[3*i+2]
		} else { // monocromatico: stesso valore su R, G e B
			g := data[i]
			img.Pix[4*i+0] = g
			img.Pix[4*i+1] = g
			img.Pix[4*i+2] = g
		}
		img.Pix[4*i+3] = 0xff
	}
	return img, nil
}

// Export salva l'immagine decodificata come file PPM in exportPath,
// con il nome <file>.ppm. Se il file esiste già non viene riesportato.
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
		_ = os.Remove(outfile) // evita file parziali
		return fmt.Errorf("%s: %w", infile, err)
	}
	return nil
}
