package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/celikbros/kapsora/internal/fiscal/ruleaudit"
)

func main() {
	mainFile := flag.String("main", "", "main Schematron XML")
	commonFile := flag.String("common", "", "common Schematron XML")
	codeFile := flag.String("codelist", "", "code list Schematron XML")
	compilerFile := flag.String("compiler", "", "SchXslt release ZIP")
	flag.Parse()
	if *mainFile == "" || *commonFile == "" || *codeFile == "" || *compilerFile == "" {
		fmt.Fprintln(os.Stderr, "all four artifact flags are required")
		os.Exit(2)
	}
	read := func(path string, limit int64) []byte {
		f, err := os.Open(path) //nolint:gosec // Offline CLI reads only the operator-selected artifact paths.
		if err != nil {
			fmt.Fprintln(os.Stderr, "artifact could not be opened")
			os.Exit(2)
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			fmt.Fprintln(os.Stderr, "artifact could not be read")
			os.Exit(2)
		}
		return b
	}
	r := ruleaudit.Audit(ruleaudit.Inputs{
		Main: read(*mainFile, 1<<20), Common: read(*commonFile, 1<<20),
		Codelist: read(*codeFile, 1<<20), CompilerZIP: read(*compilerFile, 2<<20),
	})
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		os.Exit(2)
	}
	if !r.SourceAdmissible {
		os.Exit(1)
	}
}
