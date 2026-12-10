package pricing

import (
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"
)

// SurgicalCriterionRuleCode binds a published PRICE rule to one catalogue edition and
// value. The digest is a technical key, not a medical code or tariff calculation.
func SurgicalCriterionRuleCode(systemID uuid.UUID, version, code string) string {
	sum := sha256.Sum256([]byte(systemID.String() + "\x00" + version + "\x00" + code))
	return fmt.Sprintf("SC_%X", sum[:16])
}
