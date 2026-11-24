package models

import (
	"encoding/json"
	"time"

	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"gorm.io/gorm"
)

type Model interface {
	TableName() string
	UUID() string
}

// Analyzable is a model carrying an analysis document. MergeAnalysis reads
// the merged document back through it.
type Analyzable interface {
	AnalysisDocument() common.AnalysisData
}

type Bundle struct {
	ID          string     `json:"id" gorm:"primaryKey"`
	Name        string     `json:"name" gorm:"uniqueIndex;not null"`
	Description *string    `json:"description,omitempty"`
	Active      *bool      `json:"active" gorm:"default:true;not null"`
	Software    []Software `json:"-" gorm:"many2many:bundles_software;constraint:OnDelete:CASCADE"`
	SoftwareIDs []string   `json:"softwareIds" gorm:"-"`
	CreatedAt   time.Time  `json:"createdAt" gorm:"index"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// AfterFind mirrors the preloaded association into SoftwareIDs, so the
// API keeps exposing a plain array of ids while rows live in the join
// table.
func (b *Bundle) AfterFind(*gorm.DB) error {
	b.SoftwareIDs = make([]string, 0, len(b.Software))
	for _, software := range b.Software {
		b.SoftwareIDs = append(b.SoftwareIDs, software.ID)
	}

	return nil
}

func (*Bundle) TableName() string {
	return "bundles"
}

func (b *Bundle) UUID() string {
	return b.ID
}

type Log struct {
	ID        string         `json:"id" gorm:"primaryKey"`
	Message   string         `json:"message" gorm:"not null"`
	CreatedAt time.Time      `json:"createdAt" gorm:"index"`
	UpdatedAt time.Time      `json:"updatedAt"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`

	// Entity this Log entry is about (fe. Publisher, Software, etc.)
	EntityID   *string `json:"-" gorm:"index:idx_log_entity"`
	EntityType *string `json:"-" gorm:"index:idx_log_entity"`
	Entity     string  `json:"entity,omitempty" gorm:"->;type:text GENERATED ALWAYS AS (CASE WHEN entity_id IS NULL THEN NULL ELSE ('/' || entity_type || '/' || entity_id) END) STORED;default:(-);"` //nolint:lll
}

type Catalog struct {
	ID                  string              `json:"id" gorm:"primaryKey"`
	Name                string              `json:"name" gorm:"not null"`
	AlternativeID       *string             `json:"alternativeId,omitempty" gorm:"uniqueIndex"`
	Active              *bool               `json:"active" gorm:"default:true;not null"`
	PublishersNamespace *string             `json:"publishersNamespace,omitempty"`
	Scopes              []string            `json:"scopes,omitempty" gorm:"serializer:json"`
	Sources             []CatalogSource     `json:"sources" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	Analysis            common.AnalysisData `json:"-" gorm:"type:jsonb"`
	CreatedAt           time.Time           `json:"createdAt" gorm:"index"`
	UpdatedAt           time.Time           `json:"updatedAt"`
}

type CatalogSource struct {
	ID        string    `json:"-" gorm:"primaryKey"`
	Driver    *string   `json:"driver,omitempty" gorm:"index"`
	URL       string    `json:"url" gorm:"not null"`
	Args      []string  `json:"args,omitempty" gorm:"serializer:json"`
	CatalogID string    `json:"-" gorm:"not null;index"`
	CreatedAt time.Time `json:"-" gorm:"index"`
	UpdatedAt time.Time `json:"-"`
}

func (CatalogSource) TableName() string {
	return "catalog_sources"
}

func (Catalog) TableName() string {
	return "catalogs"
}

func (c Catalog) UUID() string {
	return c.ID
}

func (c Catalog) AnalysisDocument() common.AnalysisData {
	return c.Analysis
}

type Publisher struct {
	ID            string        `json:"id" gorm:"primaryKey;index:idx_publishers_catalog_list,priority:3"`
	CatalogID     *string       `json:"catalogId,omitempty" gorm:"index;index:idx_publishers_catalog_list,priority:1"`
	Email         *string       `json:"email,omitempty"`
	Description   string        `json:"description" gorm:"uniqueIndex;not null"`
	CodeHosting   []CodeHosting `json:"codeHosting" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	Logs          []Log         `json:"-" gorm:"polymorphic:Entity;"`
	Active        *bool         `json:"active" gorm:"default:true;not null"`
	AlternativeID *string       `json:"alternativeId,omitempty" gorm:"uniqueIndex"`
	CreatedAt     time.Time     `json:"createdAt" gorm:"index;index:idx_publishers_catalog_list,priority:2"`
	UpdatedAt     time.Time     `json:"updatedAt"`
}

func (Publisher) TableName() string {
	return "publishers"
}

func (p Publisher) UUID() string {
	return p.ID
}

func (CodeHosting) TableName() string {
	return "publishers_code_hosting"
}

type CodeHosting struct {
	ID          string    `json:"-" gorm:"primaryKey"`
	URL         string    `json:"url" gorm:"not null;uniqueIndex"`
	Group       *bool     `json:"group" gorm:"default:true;not null"`
	PublisherID string    `json:"-" gorm:"index"`
	CreatedAt   time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Software struct {
	// A catalog's list reads its rows in created_at, id order. With
	// separate indexes PostgreSQL walks created_at over every catalog
	// when the catalog is newer than most rows.
	ID        string  `json:"id" gorm:"primarykey;index:idx_software_catalog_list,priority:3"`
	CatalogID *string `json:"catalogId,omitempty" gorm:"index;index:idx_software_catalog_list,priority:1"`

	// This needs to be explicitly declared, otherwise GORM won't create
	// the foreign key and will be confused about the double relationship
	// with SoftwareURLs (belongs to and has many).
	SoftwareURLID string `json:"-" gorm:"uniqueIndex;not null"`

	URL           SoftwareURL         `json:"url"`
	Aliases       SoftwareURLSlice    `json:"aliases"`
	PubliccodeYml string              `json:"publiccodeYml"`
	Logs          []Log               `json:"-" gorm:"polymorphic:Entity;"`
	Active        *bool               `json:"active" gorm:"default:true;not null"`
	Vitality      *string             `json:"vitality"`
	Analysis      common.AnalysisData `json:"-" gorm:"type:jsonb"`
	Bundles       []Bundle            `json:"-" gorm:"many2many:bundles_software"`
	CreatedAt     time.Time           `json:"createdAt" gorm:"index;index:idx_software_catalog_list,priority:2"`
	UpdatedAt     time.Time           `json:"updatedAt"`
}

func (Software) TableName() string {
	// Don't use GORM's default pluralized form ("softwares")
	return "software"
}

func (s Software) UUID() string {
	return s.ID
}

func (s Software) AnalysisDocument() common.AnalysisData {
	return s.Analysis
}

//nolint:musttag // we are using a custom MarshalJSON method
type SoftwareURL struct {
	ID  string `gorm:"primarykey"`
	URL string `gorm:"uniqueIndex:idx_software_urls_catalog_url,priority:1"`
	// Empty CatalogID is the root catalog, so root URLs also remain unique.
	CatalogID  string    `gorm:"not null;default:'';uniqueIndex:idx_software_urls_catalog_url,priority:2"`
	SoftwareID string    `gorm:"not null;index"`
	CreatedAt  time.Time `gorm:"index"`
	UpdatedAt  time.Time
}

func (su SoftwareURL) MarshalJSON() ([]byte, error) {
	return json.Marshal(su.URL)
}

func (su *SoftwareURL) UnmarshalJSON(data []byte) error {
	//nolint:wrapcheck // we want to pass along the error here
	return json.Unmarshal(data, &su.URL)
}

type SoftwareURLSlice []SoftwareURL

func (slice SoftwareURLSlice) MarshalJSON() ([]byte, error) {
	urls := make([]string, len(slice))

	for i, su := range slice {
		urls[i] = su.URL
	}

	return json.Marshal(urls)
}

func (slice *SoftwareURLSlice) UnmarshalJSON(data []byte) error {
	var urls []string
	if err := json.Unmarshal(data, &urls); err != nil {
		//nolint:wrapcheck // we want to pass along the error here
		return err
	}

	// Convert each string URL into a SoftwareURL object.
	*slice = make(SoftwareURLSlice, len(urls))
	for i, urlStr := range urls {
		(*slice)[i] = SoftwareURL{URL: urlStr}
	}

	return nil
}

type Webhook struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	URL       string    `json:"url" gorm:"index:idx_webhook_url,unique"`
	Format    string    `json:"format" gorm:"default:'default'"`
	Secret    string    `json:"-"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt time.Time `json:"updatedAt"`

	// Entity this Webhook is for (fe. Publisher, Software, etc.)
	EntityID   string `json:"-" gorm:"index:idx_webhook_url,unique"`
	EntityType string `json:"-" gorm:"index:idx_webhook_url,unique"`
}

func (Webhook) TableName() string {
	return "webhooks"
}

func (w Webhook) UUID() string {
	return w.ID
}

// Event is one entry of the audit trail. Actor is the subject of the
// token that authenticated the write, empty when the token carries none.
// An event is never soft deleted: the retention purge removes the row.
type Event struct {
	// DeletedWebhooks retains resource subscriptions for the final live delivery.
	DeletedWebhooks []Webhook `json:"-" gorm:"-"`

	ID         string    `json:"id" gorm:"primaryKey"`
	Type       string    `json:"type"`
	EntityType string    `json:"entityType"`
	EntityID   string    `json:"entityId"`
	Actor      string    `json:"actor,omitempty"`
	CreatedAt  time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt  time.Time `json:"updatedAt"`
}
