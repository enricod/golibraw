package golibraw

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// rawSample restituisce il percorso di un file RAW di prova, letto dalla
// variabile d'ambiente GOLIBRAW_TEST_RAW. Se non è impostata il test viene saltato.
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
	if res.Metadata.ScattoDataOra == "" || res.Metadata.ScattoTimestamp == 0 {
		t.Errorf("metadati di scatto mancanti: %+v", res.Metadata)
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
		t.Errorf("il file esportato non è un PPM valido")
	}

	// seconda chiamata: il file esiste già e non deve dare errori
	if err := Export(dir, info, out); err != nil {
		t.Errorf("seconda Export: %v", err)
	}
}

func TestExportMissingFile(t *testing.T) {
	dir := t.TempDir()
	out := t.TempDir()
	info, err := os.Stat(os.Args[0]) // un FileInfo qualsiasi: il file non esiste in dir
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
		t.Errorf("il file estratto non è un JPEG")
	}
}

func TestBuildImage(t *testing.T) {
	img, err := buildImage(2, 1, 3, 8, []byte{1, 2, 3, 4, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(1, 0); got.R != 4 || got.G != 5 || got.B != 6 || got.A != 0xff {
		t.Errorf("pixel errato: %v", got)
	}
	gray, err := buildImage(2, 1, 1, 8, []byte{7, 9})
	if err != nil {
		t.Fatal(err)
	}
	if got := gray.RGBAAt(1, 0); got.R != 9 || got.G != 9 || got.B != 9 || got.A != 0xff {
		t.Errorf("pixel monocromatico errato: %v", got)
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
