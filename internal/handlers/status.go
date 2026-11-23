package handlers

import (
	"github.com/gofiber/fiber/v2"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"gorm.io/gorm"
)

type Status struct {
	db *gorm.DB
}

func NewStatus(db *gorm.DB) *Status {
	return &Status{db: db}
}

// GetStatus gets status of the API.
func (s *Status) GetStatus(ctx *fiber.Ctx) error {
	ctx.Append("Cache-Control", "no-cache")

	if err := s.db.Exec("SELECT 1 WHERE true").Error; err != nil {
		return common.InternalServerError("can't connect to database", err)
	}

	return ctx.SendStatus(fiber.StatusNoContent)
}
