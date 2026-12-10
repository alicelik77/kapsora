package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/celikbros/kapsora/internal/identity"
)

type SummaryLine struct {
	Label string
	Value string
}

// RenderSummaryPDF produces a Kapsora financial summary, expressly separate
// from a fiscal invoice or an electronic document issued outside this system.
func RenderSummaryPDF(title, reference string, lines []SummaryLine, generated time.Time) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.SetAutoPageBreak(true, 17)
	pdf.SetCreationDate(generated.UTC())
	pdf.SetTitle(title, true)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-13)
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(90, 100, 115)
		pdf.CellFormat(0, 5, fmt.Sprintf("Kapsora | %s | Sayfa %d", reference, pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	pdf.SetFont("Go", "", 17)
	pdf.MultiCell(0, 10, title, "", "L", false)
	pdf.SetFont("Go", "", 9)
	pdf.MultiCell(0, 6, "Kapsora özet çıktısıdır. Mali fatura veya e-fatura belgesinin yerine geçmez.", "", "L", false)
	pdf.Ln(7)
	for _, line := range lines {
		if pdf.GetY() > 249 {
			pdf.AddPage()
		}
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(65, 75, 90)
		pdf.MultiCell(0, 5, line.Label, "", "L", false)
		value := strings.TrimSpace(line.Value)
		if value == "" {
			value = "—"
		}
		pdf.SetFont("Go", "", 11)
		pdf.SetTextColor(12, 25, 42)
		pdf.MultiCell(0, 7, value, "B", "L", false)
		pdf.Ln(2)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func printedDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("02.01.2006")
}
func ptrText(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// Keep every significant decimal digit; display formatting never rounds money.
func printedAmount(value string) string {
	parts := strings.SplitN(value, ".", 2)
	whole := parts[0]
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", strings.TrimPrefix(whole, "-")
	}
	for at := len(whole) - 3; at > 0; at -= 3 {
		whole = whole[:at] + "." + whole[at:]
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = strings.TrimRight(parts[1], "0")
	}
	for len(fraction) < 2 {
		fraction += "0"
	}
	return sign + whole + "," + fraction
}

func printedBillingStatus(status string) string {
	labels := map[string]string{
		"DRAFT": "Taslak", "SUBMITTED": "Gönderildi", "IN_BATCH": "İcmalde",
		"UNDER_REVIEW": "İncelemede", "APPROVED": "Onaylandı", "PARTIALLY_APPROVED": "Kısmen onaylandı",
		"RETURNED": "İade edildi", "REJECTED": "Reddedildi", "CANCELLED": "İptal edildi",
		"PAID": "Ödendi", "PARTIALLY_PAID": "Kısmen ödendi", "SETTLED": "Mutabakat tamamlandı",
		"CLOSED": "Kapandı", "DECIDED": "Karar verildi",
	}
	if label, ok := labels[status]; ok {
		return label
	}
	return status
}

func (s *Service) PrintInvoiceSummary(ctx context.Context, rc identity.RequestContext, id uuid.UUID) ([]byte, string, error) {
	var view InvoiceView
	electronic := ""
	coherent := false
	for attempt := 0; attempt < 3; attempt++ {
		var err error
		view, err = s.GetInvoice(ctx, rc, id)
		if err != nil {
			return nil, "", err
		}
		e, err := s.GetElectronicNumber(ctx, rc, id)
		if errors.Is(err, ErrElectronicNumberMissing) {
			coherent = true
			break
		}
		if err != nil {
			return nil, "", err
		}
		if e.RowVersion == view.Invoice.RowVersion {
			electronic = e.Number
			coherent = true
			break
		}
	}
	if !coherent {
		return nil, "", ErrVersionMismatch
	}
	r := view.Invoice
	lines := []SummaryLine{{"Sağlayıcı", r.ProviderName}, {"Ödeyici", ptrText(r.PayerName)},
		{"Sağlayıcı fatura numarası", r.InvoiceNumber}, {"Elektronik fatura numarası", electronic},
		{"Fatura tarihi", printedDate(r.InvoiceDate)}, {"Durum", printedBillingStatus(r.Status)},
		{"Para birimi", r.CurrencyCode}, {"Hizmet tutarı", printedAmount(r.LineExtensionAmount)}, {"Vergi", printedAmount(r.TaxAmount)},
		{"Ödenecek toplam", printedAmount(r.PayableAmount)}, {"Bağlı başvuru sayısı", fmt.Sprint(len(view.Allocations))}}
	for _, a := range view.Allocations {
		lines = append(lines, SummaryLine{"Başvuru / ayrılan tutar", a.ClaimReference + " / " + printedAmount(a.AllocatedAmount) + " " + a.CurrencyCode})
	}
	pdf, err := RenderSummaryPDF("Kapsora Fatura Özeti", r.InvoiceNumber, lines, s.now())
	return pdf, r.InvoiceNumber, err
}
func (s *Service) PrintBatchSummary(ctx context.Context, rc identity.RequestContext, id uuid.UUID) ([]byte, string, error) {
	view, err := s.GetBatch(ctx, rc, id)
	if err != nil {
		return nil, "", err
	}
	r := view.Batch
	lines := []SummaryLine{{"Sağlayıcı", r.ProviderName}, {"Ödeyici", ptrText(r.PayerName)},
		{"İcmal referansı", r.Reference}, {"Dönem başlangıcı", printedDate(r.PeriodFrom)},
		{"Dönem bitişi", printedDate(r.PeriodTo)}, {"Durum", printedBillingStatus(r.Status)}, {"Para birimi", r.CurrencyCode},
		{"Fatura sayısı", fmt.Sprint(r.InvoiceCount)}, {"Gönderilen toplam", printedAmount(r.SubmittedTotal)},
		{"Onaylanan toplam", printedAmount(r.ApprovedTotal)}, {"Kesinti toplamı", printedAmount(r.CutTotal)}}
	for _, item := range view.Invoices {
		lines = append(lines, SummaryLine{"Fatura / gönderilen tutar",
			item.InvoiceNumber + " / " + printedAmount(item.SubmittedAmount) + " " + item.CurrencyCode})
	}
	pdf, err := RenderSummaryPDF("Kapsora İcmal Özeti", r.Reference, lines, s.now())
	return pdf, r.Reference, err
}
