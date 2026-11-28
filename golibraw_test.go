package golibraw

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// rawSample returns the path of a test RAW file, read from the
// GOLIBRAW_TEST_RAW environment variable. If it is not set the test is skipped.
func rawSample(t *testing.T) string {
	t.Helper()
	path := os.Getenv("GOLIBRAW_TEST_RAW")
	if path == "" {
		t.Skip("GOLIBRAW_TEST_RAW non impostata: test saltato")
	}
	return path
}

func TestRaw2Image(t *testing.T) {
	path := rawSample(t)

	res, err := Raw2Image(path)
	if err != nil {
		t.Fatalf("Raw2Image: %v", err)
	}
	if res.Image == nil {
		t.Fatal("immagine nulla")
	}
	b := res.Image.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("dimensioni non valide: %v", b)
	}
	md := res.Metadata
	if md.ShotDateTime == "" || md.ShotTimestamp == 0 {
		t.Errorf("missing shooting time: %+v", md)
	}
	if md.Make == "" || md.Model == "" {
		t.Errorf("missing camera make/model: %+v", md)
	}
	if md.ISO <= 0 || md.ShutterSpeed <= 0 || md.Aperture <= 0 || md.FocalLength <= 0 {
		t.Errorf("missing exposure data: %+v", md)
	}
}

func TestRaw2ImageMissingFile(t *testing.T) {
	res, err := Raw2Image(filepath.Join(t.TempDir(), "non_esiste.cr2"))
	if err == nil {
		t.Fatal("atteso errore per file inesistente")
	}
	if res.Image != nil {
		t.Error("immagine non nulla in caso di errore")
	}
}

func TestExport(t *testing.T) {
	path := rawSample(t)
	dir, _ := filepath.Split(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	out := t.TempDir()
	if err := Export(dir, info, out); err != nil {
		t.Fatalf("Export: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, info.Name()+".ppm"))
	if err != nil {
		t.Fatalf("file PPM non creato: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("P6")) {
		t.Errorf("the exported file is not a valid PPM")
	}

	// second call: the file already exists and must not return errors
	if err := Export(dir, info, out); err != nil {
		t.Errorf("second Export: %v", err)
	}
}

func TestExportMissingFile(t *testing.T) {
	dir := t.TempDir()
	out := t.TempDir()
	// FileInfo of a file that does not exist in dir: Export must fail
	// without creating the output file
	fake := filepath.Join(t.TempDir(), "non_esiste.cr2")
	if err := os.WriteFile(fake, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(fake)
	if err != nil {
		t.Fatal(err)
	}
	if err := Export(dir, info, out); err == nil {
		t.Fatal("atteso errore per file inesistente")
	}
	if _, err := os.Stat(filepath.Join(out, info.Name()+".ppm")); !os.IsNotExist(err) {
		t.Error("file di output creato nonostante l'errore")
	}
}

func TestExportEmbeddedJPEG(t *testing.T) {
	path := rawSample(t)
	dir, _ := filepath.Split(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	out := t.TempDir()
	outfile, err := ExportEmbeddedJPEG(dir, info, out)
	if err != nil {
		t.Fatalf("ExportEmbeddedJPEG: %v", err)
	}
	data, err := os.ReadFile(outfile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		t.Errorf("the extracted file is not a JPEG")
	}
}

func TestBuildImage(t *testing.T) {
	img, err := buildImage(2, 1, 3, 8, []byte{1, 2, 3, 4, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(1, 0); got.R != 4 || got.G != 5 || got.B != 6 || got.A != 0xff {
		t.Errorf("wrong pixel: %v", got)
	}
	gray, err := buildImage(2, 1, 1, 8, []byte{7, 9})
	if err != nil {
		t.Fatal(err)
	}
	if got := gray.RGBAAt(1, 0); got.R != 9 || got.G != 9 || got.B != 9 || got.A != 0xff {
		t.Errorf("wrong monochrome pixel: %v", got)
	}
	if _, err := buildImage(2, 1, 3, 16, make([]byte, 12)); err == nil {
		t.Error("atteso errore per 16 bit")
	}
	if _, err := buildImage(2, 2, 3, 8, make([]byte, 3)); err == nil {
		t.Error("atteso errore per buffer corto")
	}
	if _, err := buildImage(2, 1, 2, 8, make([]byte, 4)); err == nil {
		t.Error("atteso errore per 4 colori")
	}
}
