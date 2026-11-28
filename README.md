# golibraw

Semplice wrapper Go per [LibRaw](https://www.libraw.org/), per leggere i file RAW
delle fotocamere, esportarli come PPM o estrarne il JPEG incorporato.

## Requisiti

- Go 1.22 o successivo (cgo abilitato)
- LibRaw installata con il file `libraw.pc` per pkg-config
  (es. `apt install libraw-dev` su Debian/Ubuntu, `brew install libraw` su macOS)

## Installazione

```sh
go get github.com/enricod/golibraw
```

## Uso

```go
res, err := golibraw.Raw2Image("/foto/IMG_0001.CR2")
if err != nil {
    log.Fatal(err)
}
fmt.Println(res.Image.Bounds(), res.Metadata.ScattoDataOra)

// esporta come PPM in ./out/IMG_0001.CR2.ppm
info, _ := os.Stat("/foto/IMG_0001.CR2")
err = golibraw.Export("/foto", info, "./out")

// estrae il JPEG incorporato in ./out/IMG_0001.CR2_embedded.jpg
path, err := golibraw.ExportEmbeddedJPEG("/foto", info, "./out")
```

`Raw2Image` restituisce un `golibraw.Result` con l'immagine RGBA a 8 bit
(`Result.Image`) e i metadati di scatto (`Result.Metadata`).

Le funzioni `Export` ed `ExportEmbeddedJPEG` non riesportano un file se il file
di output esiste già.

## Test

I test richiedono un file RAW di prova, indicato con la variabile d'ambiente
`GOLIBRAW_TEST_RAW`. Senza di essa i test che usano un file reale vengono saltati.

```sh
GOLIBRAW_TEST_RAW=/percorso/foto.cr2 go test ./...
```

## Licenza

Vedi [LICENSE](LICENSE).
