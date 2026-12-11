package provision

import (
	"bytes"
	"fmt"
	"time"
	_ "time/tzdata"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/goregular"
)

const TemplateVersion = 1

// Snapshot is the exact HEALTH-classified content printed for one artifact revision.
// Its values come from locked server records, never from a browser-supplied form.
type Snapshot struct {
	ArtifactID                 string    `json:"artifactId"`
	Revision                   int       `json:"revision"`
	RequestID                  string    `json:"requestId"`
	RequestReference           string    `json:"requestReference"`
	AuthorizationID            string    `json:"authorizationId"`
	AuthorizationReference     string    `json:"authorizationReference"`
	CaseID                     string    `json:"caseId,omitempty"`
	PersonID                   string    `json:"personId"`
	PersonName                 string    `json:"personName"`
	ProviderOrganizationID     string    `json:"providerOrganizationId,omitempty"`
	ProviderName               string    `json:"providerName,omitempty"`
	ServiceNames               []string  `json:"serviceNames,omitempty"`
	ServiceDate                string    `json:"serviceDate"`
	TimeZone                   string    `json:"timeZone"`
	AuthorizationStatus        string    `json:"authorizationStatus"`
	GeneratedAt                time.Time `json:"generatedAt"`
	AdmissionAt                string    `json:"admissionAt,omitempty"`
	DischargeAt                string    `json:"dischargeAt,omitempty"`
	TemplateVersion            int       `json:"templateVersion"`
	TemplatePolicyID           string    `json:"templatePolicyId,omitempty"`
	TemplateSourceRef          string    `json:"templateSourceRef,omitempty"`
	TemplateEffectiveFrom      string    `json:"templateEffectiveFrom,omitempty"`
	SourceAuthorizationVersion int64     `json:"sourceAuthorizationVersion"`
	SourceRequestVersion       int       `json:"sourceRequestVersion"`
	SourceStayVersion          int64     `json:"sourceStayVersion,omitempty"`
}

// RenderPDF produces the canonical, printable bytes. Layout uses MultiCell so long
// Turkish text wraps; fpdf's embedded UTF-8 Go font needs no host font or binary.
func RenderPDF(s Snapshot) ([]byte, error) {
	zone := s.TimeZone
	if zone == "" {
		zone = "Europe/Istanbul"
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	formatMoment := func(raw string) string {
		if raw == "" {
			return ""
		}
		moment, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return raw
		}
		return moment.In(location).Format("02.01.2006 15:04") + " (" + zone + ")"
	}
	status := map[string]string{"ACTIVE": "Aktif", "PARTIALLY_USED": "Kısmen kullanıldı", "USED": "Kullanıldı", "EXPIRED": "Süresi doldu", "CANCELLED": "İptal edildi"}[s.AuthorizationStatus]
	if status == "" {
		status = s.AuthorizationStatus
	}
	serviceDate := s.ServiceDate
	if parsed, err := time.Parse("2006-01-02", serviceDate); err == nil {
		serviceDate = parsed.Format("02.01.2006")
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(true, 17)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-13)
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(90, 100, 115)
		pdf.CellFormat(0, 5, fmt.Sprintf("Kapsora | Belge %s | Sayfa %d", s.ArtifactID, pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.SetTitle("Kapsora provizyon formu", true)
	pdf.SetAuthor("Kapsora", true)
	pdf.SetCreationDate(s.GeneratedAt.UTC())
	pdf.AddPage()
	pdf.SetFont("Go", "", 17)
	pdf.MultiCell(0, 10, "Kapsora Provizyon Formu", "", "L", false)
	pdf.SetFont("Go", "", 9)
	pdf.MultiCell(0, 6, "Kapsora iç kaydıdır. Dış kurum onay numarası veya imzası değildir.", "", "L", false)
	pdf.Ln(6)
	rows := [][2]string{
		{"Üye", s.PersonName},
		{"Sağlayıcı kuruluş", s.ProviderName},
		{"Talep referansı", s.RequestReference},
		{"Ön onay referansı", s.AuthorizationReference},
		{"Takip/vaka kaydı", s.CaseID},
		{"Hizmet tarihi", serviceDate},
		{"Ön onay durumu", status},
		{"Yatış zamanı", formatMoment(s.AdmissionAt)},
		{"Taburcu zamanı", formatMoment(s.DischargeAt)},
		{"Oluşturulma zamanı", s.GeneratedAt.In(location).Format("02.01.2006 15:04") + " (" + zone + ")"},
		{"Form revizyonu", fmt.Sprint(s.Revision)},
	}
	for _, name := range s.ServiceNames {
		rows = append(rows, [2]string{"Onaylanan hizmet", name})
	}
	pdf.SetFont("Go", "", 11)
	for _, row := range rows {
		if pdf.GetY() > 252 {
			pdf.AddPage()
			pdf.SetFont("Go", "", 11)
		}
		value := row[1]
		if value == "" {
			value = "—"
		}
		pdf.SetTextColor(65, 75, 90)
		pdf.MultiCell(0, 6, row[0], "", "L", false)
		pdf.SetTextColor(12, 25, 42)
		pdf.MultiCell(0, 7, value, "B", "L", false)
		pdf.Ln(2)
	}
	pdf.Ln(8)
	pdf.MultiCell(0, 7, "Teslim alan imzası: ___________________________", "", "L", false)
	pdf.MultiCell(0, 7, "İmza tarihi: ___________________________", "", "L", false)
	pdf.SetFont("Go", "", 8)
	pdf.Ln(8)
	pdf.MultiCell(0, 5, "İç belge kimliği: "+s.ArtifactID+"  |  Şablon: "+fmt.Sprint(s.TemplateVersion), "", "L", false)
	if s.TemplatePolicyID != "" {
		pdf.MultiCell(0, 5, "Şablon kararı: "+s.TemplateSourceRef+" | "+s.TemplateEffectiveFrom+" | "+s.TemplatePolicyID, "", "L", false)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
