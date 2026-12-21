// Command gen packs SAP's lists into ../data.tsv.gz.
//
//	go run ./pkg/cleancore/gen <dir with the JSON files> <date of SAP's commit>
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/acradibotC/sap-connect-agent/pkg/cleancore"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: gen <dir> <yyyy-mm-dd>")
	}
	lists := map[string][]*cleancore.Entry{}
	for _, d := range cleancore.Datasets {
		b, err := os.ReadFile(filepath.Join(os.Args[1], d.File))
		if err != nil {
			log.Fatal(err)
		}
		if lists[d.ID], err = cleancore.Decode(b); err != nil {
			log.Fatal(d.File, ": ", err)
		}
	}
	f, err := os.Create(filepath.Join("pkg", "cleancore", "data.tsv.gz"))
	if err != nil {
		log.Fatal(err)
	}
	if err := cleancore.Pack(f, os.Args[2], lists); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
