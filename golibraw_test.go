package golibraw

import (
	"bytes"
	"encoding/binary"
	"image/color"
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

func TestRaw2Image16(t *testing.T) {
	path := rawSample(t)

	res8, err := Raw2Image(path)
	if err != nil {
		t.Fatalf("Raw2Image: %v", err)
	}
	res16, err := Raw2Image16(path)
	if err != nil {
		t.Fatalf("Raw2Image16: %v", err)
	}
	if res16.Image.Bounds() != res8.Image.Bounds() {
		t.Fatalf("bounds differ: 8 bit %v, 16 bit %v", res8.Image.Bounds(), res16.Image.Bounds())
	}
	if res16.Metadata != res8.Metadata {
		t.Errorf("metadata differ: %+v vs %+v", res8.Metadata, res16.Metadata)
	}

	// the same picture at 16 bits, scaled down to 8, must match the 8-bit output
	var maxDiff, sumDiff, n int
	b := res8.Image.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c8 := res8.Image.RGBAAt(x, y)
			c16 := res16.Image.RGBA64At(x, y)
			for _, d := range []int{
				int(c16.R>>8) - int(c8.R),
				int(c16.G>>8) - int(c8.G),
				int(c16.B>>8) - int(c8.B),
			} {
				if d < 0 {
					d = -d
				}
				if d > maxDiff {
					maxDiff = d
				}
				sumDiff += d
				n++
			}
			if c16.A != 0xffff {
				t.Fatalf("alpha at (%d,%d) is %d, want 65535", x, y, c16.A)
			}
		}
	}
	t.Logf("max diff %d, mean diff %.3f", maxDiff, float64(sumDiff)/float64(n))
	if maxDiff > 2 {
		t.Errorf("16-bit output does not match 8-bit output: max diff %d", maxDiff)
	}
}

func TestBuildImage16(t *testing.T) {
	// two RGB pixels, samples in host byte order as LibRaw writes them
	data := make([]byte, 12)
	for i := 0; i < 6; i++ {
		binary.NativeEndian.PutUint16(data[2*i:], uint16(0x1000*(i+1)+i))
	}
	img, err := buildImage16(2, 1, 3, 16, data)
	if err != nil {
		t.Fatal(err)
	}
	got := img.RGBA64At(1, 0)
	want := color.RGBA64{
		R: binary.NativeEndian.Uint16(data[6:]),
		G: binary.NativeEndian.Uint16(data[8:]),
		B: binary.NativeEndian.Uint16(data[10:]),
		A: 0xffff,
	}
	if got != want {
		t.Errorf("wrong pixel: got %v, want %v", got, want)
	}

	if _, err := buildImage16(2, 1, 3, 8, make([]byte, 12)); err == nil {
		t.Error("expected error for 8 bits")
	}
	if _, err := buildImage16(2, 2, 3, 16, make([]byte, 12)); err == nil {
		t.Error("expected error for short buffer")
	}
}

func TestExportOverwrite(t *testing.T) {
	path := rawSample(t)
	dir, _ := filepath.Split(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	target := filepath.Join(out, info.Name()+".ppm")

	// an existing file is kept by default...
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Export(dir, info, out); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Fatal("existing file replaced without WithOverwrite")
	}

	// ...and replaced with WithOverwrite
	if err := Export(dir, info, out, WithOverwrite()); err != nil {
		t.Fatalf("Export with WithOverwrite: %v", err)
	}
	if data, _ := os.ReadFile(target); !bytes.HasPrefix(data, []byte("P6")) {
		t.Error("existing file not replaced with WithOverwrite")
	}

	// no temporary files are left behind
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only the output file, found %d entries", len(entries))
	}
}

func TestExportEmbeddedJPEGOverwrite(t *testing.T) {
	path := rawSample(t)
	dir, _ := filepath.Split(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	target := filepath.Join(out, info.Name()+"_embedded.jpg")

	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportEmbeddedJPEG(dir, info, out); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Fatal("existing file replaced without WithOverwrite")
	}
	if _, err := ExportEmbeddedJPEG(dir, info, out, WithOverwrite()); err != nil {
		t.Fatalf("ExportEmbeddedJPEG with WithOverwrite: %v", err)
	}
	if data, _ := os.ReadFile(target); !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		t.Error("existing file not replaced with WithOverwrite")
	}
}
