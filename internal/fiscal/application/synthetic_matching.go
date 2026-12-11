package application

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrSyntheticMatchUnavailable = errors.New("synthetic matching unavailable")
var ErrSyntheticMatchConflict = errors.New("synthetic matching conflict")
var ErrSyntheticMatchBusy = errors.New("synthetic matching run busy")

type SyntheticMatchCohort struct {
	ID                     uuid.UUID  `json:"id"`
	ProviderOrganizationID uuid.UUID  `json:"providerOrganizationId"`
	ScenarioKey            string     `json:"scenarioKey"`
	FixtureSet             string     `json:"fixtureSet"`
	FixtureVersion         int        `json:"fixtureVersion"`
	GeneratorVersion       string     `json:"generatorVersion"`
	PolicyVersion          string     `json:"policyVersion"`
	ManifestSHA256         string     `json:"manifestSha256"`
	TargetSetSHA256        string     `json:"targetSetSha256"`
	SourceCount            int        `json:"sourceCount"`
	TargetCount            int        `json:"targetCount"`
	EnrolledCount          int        `json:"enrolledCount"`
	LatestRunID            *uuid.UUID `json:"latestRunId"`
	State                  string     `json:"state"`
	RowVersion             int64      `json:"rowVersion"`
	CreatedBy              uuid.UUID  `json:"createdBy"`
	CreatedAt              time.Time  `json:"createdAt"`
	SealedAt               *time.Time `json:"sealedAt"`
	CompletedAt            *time.Time `json:"completedAt"`
}
type SyntheticMatchRun struct {
	ID                   uuid.UUID  `json:"id"`
	CohortID             uuid.UUID  `json:"cohortId"`
	Status               string     `json:"status"`
	NextSequence         int        `json:"nextSequence"`
	LeaseUntil           *time.Time `json:"leaseUntil"`
	MatchedCount         int        `json:"matchedCount"`
	AmbiguousCount       int        `json:"ambiguousCount"`
	UnknownProviderCount int        `json:"unknownProviderCount"`
	UnmatchedCount       int        `json:"unmatchedCount"`
	InvalidSourceCount   int        `json:"invalidSourceCount"`
	ManifestSHA256       string     `json:"manifestSha256"`
	TargetSetSHA256      string     `json:"targetSetSha256"`
	PolicyVersion        string     `json:"policyVersion"`
	StartedAt            time.Time  `json:"startedAt"`
	CompletedAt          *time.Time `json:"completedAt"`
}
type SyntheticMatchTrace struct {
	Sequence   int       `json:"sequence"`
	InboxID    uuid.UUID `json:"inboxId"`
	RawSHA256  string    `json:"rawSha256"`
	Outcome    string    `json:"outcome"`
	TargetKey  string    `json:"targetKey,omitempty"`
	ReasonCode string    `json:"reasonCode"`
	ObservedAt time.Time `json:"observedAt"`
}
type SyntheticMatchTracePage struct {
	Items        []SyntheticMatchTrace `json:"items"`
	NextSequence *int                  `json:"nextSequence,omitempty"`
}

type SyntheticMatchService struct {
	inbox   *Service
	enabled func() bool
}

func NewSyntheticMatchService(inbox *Service, enabled func() bool) (*SyntheticMatchService, error) {
	if inbox == nil || enabled == nil {
		return nil, errors.New("synthetic matching requires inbox and runtime gate")
	}
	return &SyntheticMatchService{inbox: inbox, enabled: enabled}, nil
}
