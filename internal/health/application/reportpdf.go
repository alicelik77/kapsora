package application

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/goregular"
)

// RenderReportPDF prints the stored version as Kapsora clinical content. It does not
// represent a clinician signature or an external payer decision.
func RenderReportPDF(view ReportView) ([]byte, error) {
	if view.Projection != ProjectionClinical {
		return nil, fmt.Errorf("health: clinical projection required for print")
	}
	r := view.Report
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(true, 17)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.SetCreationDate(r.CreatedAt.UTC())
	pdf.SetTitle("Kapsora tedavi raporu "+r.Reference, true)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-13)
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(90, 100, 115)
		pdf.CellFormat(0, 5, fmt.Sprintf("Kapsora | %s / %d | Sayfa %d", r.Reference, r.VersionNo, pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	pdf.SetFont("Go", "", 17)
	pdf.MultiCell(0, 10, "Tedavi Raporu", "", "L", false)
	pdf.SetFont("Go", "", 9)
	pdf.MultiCell(0, 6, "Kapsora klinik kayıt çıktısıdır. Hekim imzası veya dış kurum onayı yerine geçmez.", "", "L", false)
	pdf.Ln(5)
	row := func(label, value string) {
		if pdf.GetY() > 246 {
			pdf.AddPage()
		}
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(65, 75, 90)
		pdf.MultiCell(0, 5, label, "", "L", false)
		pdf.SetFont("Go", "", 11)
		pdf.SetTextColor(12, 25, 42)
		if strings.TrimSpace(value) == "" {
			value = "—"
		}
		pdf.MultiCell(0, 7, value, "B", "L", false)
		pdf.Ln(2)
	}
	row("Rapor referansı / sürümü", fmt.Sprintf("%s / %d", r.Reference, r.VersionNo))
	row("Durum", r.Status)
	row("Kişi kimliği", r.PersonID.String())
	row("Rapor türü", r.ReportType)
	row("Alt tür", ptrReportText(r.ReportSubtype))
	row("Düzenlenme tarihi", r.IssuedAt.Format("02.01.2006"))
	row("Geçerlilik", r.ValidFrom.Format("02.01.2006")+" - "+r.ValidTo.Format("02.01.2006"))
	row("Harici rapor numarası", ptrReportText(r.ExternalReportNumber))
	row("Hazırlanma türü", ptrReportText(r.PreparationType))
	if r.SpecialtyDetails != nil {
		d := r.SpecialtyDetails
		row("Ayrıntı şeması", d.SchemaVersion)
		if d.PlannedAdmissionDate != nil {
			row("Planlanan yatış tarihi", *d.PlannedAdmissionDate)
		}
		if d.AttemptCount != nil {
			row("Deneme sayısı", fmt.Sprint(*d.AttemptCount))
		}
		if d.FactorCode != nil {
			row("Faktör", *d.FactorCode)
		}
		if d.FemaleDiagnosisCode != nil {
			row("Kadın tanı kodu", *d.FemaleDiagnosisCode)
		}
		if d.MaleDiagnosisCode != nil {
			row("Erkek tanı kodu", *d.MaleDiagnosisCode)
		}
		if d.SharedChild != nil {
			row("Ortak çocuk", reportBool(*d.SharedChild))
		}
		if d.StemCellTreatment != nil {
			row("Kök hücre tedavisi", reportBool(*d.StemCellTreatment))
		}
		if d.SelectedServiceDefinitionID != nil {
			row("Seçilen hizmet", d.SelectedServiceDefinitionID.String())
		}
		if d.DiagnosisExplanation != nil {
			row("Tanı açıklaması", *d.DiagnosisExplanation)
		}
	}
	row("Klinik özet", ptrReportText(r.ClinicalSummary))
	for i, service := range view.Services {
		row(fmt.Sprintf("Hizmet %d", i+1), fmt.Sprintf("%s - %s | Miktar: %s | Tutar: %s %s", service.ServiceCode, service.ServiceName, ptrReportText(service.CoveredQuantity), ptrReportText(service.CoveredAmount), ptrReportText(service.CurrencyCode)))
		if service.Notes != nil {
			row("Hizmet notu", *service.Notes)
		}
	}
	if len(view.Documents) > 0 {
		row("Ekler", fmt.Sprintf("%d ayrı belge; bu çıktıya gömülmemiştir", len(view.Documents)))
	}
	row("İnceleme notu", ptrReportText(r.ReviewComment))
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func ptrReportText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func reportBool(value bool) string {
	if value {
		return "Evet"
	}
	return "Hayır"
}
