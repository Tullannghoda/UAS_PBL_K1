package service

import (
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

type NotificationService struct {
	notifications repository.NotificationRepository
}

func NewNotificationService(notifications repository.NotificationRepository) *NotificationService {
	return &NotificationService{notifications: notifications}
}

func (s *NotificationService) Mine(c *fiber.Ctx) error {
	userID, ok := helper.GetUserID(c)
	if !ok {
		return helper.Unauthorized("autentikasi diperlukan")
	}

	limit := helper.NormalizeLimit(
		helper.QueryInt(c, "limit", helper.DefaultLimit),
		helper.DefaultLimit,
		helper.MaxLimit,
	)

	items, err := s.notifications.FindByUser(c.UserContext(), userID, limit)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, items)
}
