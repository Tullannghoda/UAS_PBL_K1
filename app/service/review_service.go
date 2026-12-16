package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

const (
	reviewUsernameLocalKey = "username"
	maxReviewTags          = 5
	maxReviewTagLength     = 30
)

type ReviewService struct {
	reviews repository.ReviewRepository
	catalog repository.CatalogRepository
}

func NewReviewService(reviews repository.ReviewRepository, catalog repository.CatalogRepository) *ReviewService {
	return &ReviewService{reviews: reviews, catalog: catalog}
}

// Create godoc
// @Summary      Tulis ulasan produk
// @Description  Satu pelanggan maksimal satu ulasan per produk. Butuh permission review:create.
// @Tags         Ulasan
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path      int                        true  "ID produk"
// @Param        body  body      model.CreateReviewRequest  true  "Isi ulasan"
// @Success      201   {object}  model.WebResponse{data=model.ProductReview}
// @Failure      401   {object}  model.ErrorResponse
// @Failure      403   {object}  model.ErrorResponse
// @Failure      404   {object}  model.ErrorResponse
// @Failure      409   {object}  model.ErrorResponse
// @Failure      422   {object}  model.ErrorResponse
// @Router       /products/{id}/reviews [post]
func (s *ReviewService) Create(c *fiber.Ctx) error {
	productID, err := helper.ParseIDParam(c, "id")
	if err != nil {
		return err
	}

	userID, ok := helper.GetUserID(c)
	if !ok {
		return helper.Unauthorized("autentikasi diperlukan")
	}
	username, _ := c.Locals(reviewUsernameLocalKey).(string)

	var req model.CreateReviewRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	comment := strings.TrimSpace(req.Comment)
	if comment == "" {
		return helper.BadRequest("komentar tidak boleh kosong")
	}
	tags, err := cleanReviewTags(req.Tags)
	if err != nil {
		return err
	}

	ctx := c.UserContext()
	if err := s.ensureProductExists(ctx, productID); err != nil {
		return err
	}
	if err := s.ensureCanReview(ctx, userID, productID); err != nil {
		return err
	}

	created, err := s.reviews.Create(ctx, model.ProductReview{
		ProductID: productID,
		UserID:    userID,
		Username:  username,
		Rating:    req.Rating,
		Comment:   comment,
		Tags:      tags,
	})
	if err != nil {
		if errors.Is(err, repository.ErrReviewDuplicate) {
			return helper.Conflict("anda sudah pernah memberi ulasan untuk produk ini")
		}
		return helper.Internal(err)
	}

	return helper.Created(c, fmt.Sprintf("/api/v1/products/%d/reviews", productID), created)
}

// List godoc
// @Summary      Daftar ulasan produk
// @Description  Ulasan terbaru lebih dulu, dengan cursor pagination. Publik.
// @Tags         Ulasan
// @Produce      json
// @Param        id      path      int     true   "ID produk"
// @Param        cursor  query     string  false  "Cursor halaman berikutnya"
// @Param        limit   query     int     false  "Jumlah data (default 20, maks 100)"
// @Success      200     {object}  model.CursorResponse{data=[]model.ProductReview}
// @Failure      400     {object}  model.ErrorResponse
// @Failure      404     {object}  model.ErrorResponse
// @Router       /products/{id}/reviews [get]
func (s *ReviewService) List(c *fiber.Ctx) error {
	productID, err := helper.ParseIDParam(c, "id")
	if err != nil {
		return err
	}

	limit := helper.NormalizeLimit(helper.QueryInt(c, "limit", helper.DefaultLimit), helper.DefaultLimit, helper.MaxLimit)
	afterID, err := decodeReviewCursor(c.Query("cursor"))
	if err != nil {
		return err
	}

	ctx := c.UserContext()
	if err := s.ensureProductExists(ctx, productID); err != nil {
		return err
	}

	reviews, hasMore, err := s.reviews.ListByProduct(ctx, productID, afterID, limit)
	if err != nil {
		if errors.Is(err, repository.ErrInvalidReviewCursor) {
			return helper.BadRequest("cursor tidak valid")
		}
		return helper.Internal(err)
	}

	meta := model.CursorMeta{Limit: limit, HasMore: hasMore}
	if hasMore && len(reviews) > 0 {
		meta.NextCursor = encodeReviewCursor(reviews[len(reviews)-1].ID)
	}
	return helper.SuccessCursor(c, reviews, meta)
}

func (s *ReviewService) ensureProductExists(ctx context.Context, productID int64) error {
	exists, err := s.catalog.ProductExists(ctx, productID)
	if err != nil {
		return helper.Internal(err)
	}
	if !exists {
		return helper.NotFound("produk tidak ditemukan")
	}
	return nil
}

func (s *ReviewService) ensureCanReview(ctx context.Context, userID, productID int64) error {
	eligible, err := s.catalog.HasCompletedOrderForProduct(ctx, userID, productID)
	if err != nil {
		return helper.Internal(err)
	}
	if !eligible {
		return helper.Forbidden("ulasan hanya dapat diberikan setelah pesanan produk ini selesai")
	}
	return nil
}

func cleanReviewTags(raw []string) ([]string, error) {
	tags := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, t := range raw {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxReviewTagLength {
			return nil, helper.BadRequest(fmt.Sprintf("setiap tag maksimal %d karakter", maxReviewTagLength))
		}
		key := strings.ToLower(t)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		tags = append(tags, t)
	}
	if len(tags) > maxReviewTags {
		return nil, helper.BadRequest(fmt.Sprintf("tag maksimal %d buah", maxReviewTags))
	}
	return tags, nil
}

func encodeReviewCursor(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(id))
}

func decodeReviewCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", helper.BadRequest("cursor tidak valid")
	}
	return string(raw), nil
}