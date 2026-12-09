package service

import (
	"strconv"
	"strings"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

const maxSearchLength = 100

type CatalogService struct {
	repo repository.CatalogRepository
}

func NewCatalogService(repo repository.CatalogRepository) *CatalogService {
	return &CatalogService{repo: repo}
}

func (s *CatalogService) Categories(c *fiber.Ctx) error {
	categories, err := s.repo.ListCategories(c.UserContext())
	if err != nil {
		return helper.Internal(err)
	}
	return helper.Success(c, categories)
}

func (s *CatalogService) Products(c *fiber.Ctx) error {
	cursorID, limit, err := helper.ParseCursorQuery(c)
	if err != nil {
		return err
	}

	categoryID, err := parseCategoryID(c.Query("category_id"))
	if err != nil {
		return err
	}

	search := strings.TrimSpace(c.Query("search"))
	if len(search) > maxSearchLength {
		return helper.BadRequest("kata kunci pencarian terlalu panjang")
	}

	products, hasMore, err := s.repo.ListProducts(c.UserContext(), model.ProductFilter{
		CategoryID: categoryID,
		Search:     search,
		CursorID:   cursorID,
		Limit:      limit,
	})
	if err != nil {
		return helper.Internal(err)
	}

	meta := model.CursorMeta{Limit: limit, HasMore: hasMore}
	if hasMore && len(products) > 0 {
		meta.NextCursor = helper.EncodeCursor(products[len(products)-1].ID)
	}
	return helper.SuccessCursor(c, products, meta)
}

func parseCategoryID(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, helper.BadRequest("category_id harus berupa angka positif")
	}
	return id, nil
}