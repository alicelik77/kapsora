// Package mock contains a checked-in, offline synthetic fixture catalog.
// It never uploads documents or creates invoices, claims, or payments.
package mock

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/intake"
)

const FixtureSet = "synthetic-ubl-invoice"
const FixtureVersion = 1

//go:embed testdata/*.xml
var fixtureFiles embed.FS

type Fixture struct {
	Key, File, SHA256   string
	EnvelopeID, ETTN    uuid.UUID
	SyntheticReceivedAt time.Time
}

var catalog = map[string]Fixture{
	"invoice-1":           {Key: "invoice-1", File: "testdata/synthetic_invoice_1.xml", SHA256: "428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3", EnvelopeID: uuid.MustParse("20000000-0000-4000-8000-000000000001"), ETTN: uuid.MustParse("10000000-0000-4000-8000-000000000001"), SyntheticReceivedAt: time.Date(2026, 11, 11, 9, 0, 1, 0, time.UTC)},
	"invoice-2":           {Key: "invoice-2", File: "testdata/synthetic_invoice_2.xml", SHA256: "b80797f604c1e1dbf0cf677a2b650bd87917319a036733ed7fe8963683f5971e", EnvelopeID: uuid.MustParse("20000000-0000-4000-8000-000000000002"), ETTN: uuid.MustParse("10000000-0000-4000-8000-000000000002"), SyntheticReceivedAt: time.Date(2026, 11, 11, 9, 0, 2, 0, time.UTC)},
	"invoice-3":           {Key: "invoice-3", File: "testdata/synthetic_invoice_3.xml", SHA256: "d42a976bdddf84f4afba8593ef23a6d396aca34a6768d7b94c72280b89f44e08", EnvelopeID: uuid.MustParse("20000000-0000-4000-8000-000000000003"), ETTN: uuid.MustParse("10000000-0000-4000-8000-000000000003"), SyntheticReceivedAt: time.Date(2026, 11, 11, 9, 0, 3, 0, time.UTC)},
	"invoice-1-duplicate": {Key: "invoice-1-duplicate", File: "testdata/synthetic_invoice_1.xml", SHA256: "428fe9ef739ee88ebf4033cdaec7a541761e4e8c487fe94b6cfb42aa737ce6b3", EnvelopeID: uuid.MustParse("20000000-0000-4000-8000-000000000004"), ETTN: uuid.MustParse("10000000-0000-4000-8000-000000000001"), SyntheticReceivedAt: time.Date(2026, 11, 11, 9, 0, 4, 0, time.UTC)},
	"invoice-1-altered":   {Key: "invoice-1-altered", File: "testdata/synthetic_invoice_1_altered.xml", SHA256: "26dfba5c71c71994ca2d4cc99d7bfd10eaf540321a5e23faad5dfd70ca24454a", EnvelopeID: uuid.MustParse("20000000-0000-4000-8000-000000000005"), ETTN: uuid.MustParse("10000000-0000-4000-8000-000000000001"), SyntheticReceivedAt: time.Date(2026, 11, 11, 9, 0, 5, 0, time.UTC)},
}

var ErrUnknownFixture = errors.New("synthetic fiscal fixture not in catalog")
var ErrCatalogIntegrity = errors.New("synthetic fiscal fixture catalog integrity failure")

func Lookup(key string) (Fixture, []byte, error) {
	f, ok := catalog[key]
	if !ok {
		return Fixture{}, nil, ErrUnknownFixture
	}
	raw, err := fixtureFiles.ReadFile(f.File)
	if err != nil {
		return Fixture{}, nil, ErrCatalogIntegrity
	}
	hash := sha256.Sum256(raw)
	if hex.EncodeToString(hash[:]) != f.SHA256 {
		return Fixture{}, nil, ErrCatalogIntegrity
	}
	parsed, err := intake.Parse(raw, intake.Limits{})
	if err != nil || parsed.UUID != f.ETTN.String() || parsed.RawSHA256 != f.SHA256 {
		return Fixture{}, nil, ErrCatalogIntegrity
	}
	return f, raw, nil
}
func Keys() []string {
	return []string{"invoice-1", "invoice-2", "invoice-3", "invoice-1-duplicate", "invoice-1-altered"}
}
