package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bakeorder/app/model"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const reviewCollectionName = "product_reviews"

var (
	ErrReviewDuplicate     = errors.New("ulasan untuk produk ini sudah ada")
	ErrInvalidReviewCursor = errors.New("cursor ulasan tidak valid")
)

type ReviewRepository interface {
	EnsureIndexes(ctx context.Context) error
	Create(ctx context.Context, review model.ProductReview) (model.ProductReview, error)
	ListByProduct(ctx context.Context, productID int64, afterID string, limit int) ([]model.ProductReview, bool, error)
}

type reviewMongoRepository struct {
	coll *mongo.Collection
}

func NewReviewRepository(db *mongo.Database) ReviewRepository {
	return &reviewMongoRepository{coll: db.Collection(reviewCollectionName)}
}

type reviewDocument struct {
	ID        bson.ObjectID `bson:"_id,omitempty"`
	ProductID int64         `bson:"product_id"`
	UserID    int64         `bson:"user_id"`
	Username  string        `bson:"username"`
	Rating    int           `bson:"rating"`
	Comment   string        `bson:"comment"`
	Tags      []string      `bson:"tags"`
	CreatedAt time.Time     `bson:"created_at"`
	UpdatedAt time.Time     `bson:"updated_at"`
}

func (d reviewDocument) toModel() model.ProductReview {
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	return model.ProductReview{
		ID:        d.ID.Hex(),
		ProductID: d.ProductID,
		UserID:    d.UserID,
		Username:  d.Username,
		Rating:    d.Rating,
		Comment:   d.Comment,
		Tags:      tags,
		CreatedAt: d.CreatedAt,
		UpdatedAt: d.UpdatedAt,
	}
}

func (r *reviewMongoRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "product_id", Value: 1}, {Key: "user_id", Value: 1}},
			Options: options.Index().
				SetUnique(true).
				SetName("product_user_unique"),
		},
		{
			Keys: bson.D{{Key: "product_id", Value: 1}, {Key: "_id", Value: -1}},
			Options: options.Index().
				SetName("product_latest"),
		},
	})
	if err != nil {
		return fmt.Errorf("create review indexes: %w", err)
	}
	return nil
}

func (r *reviewMongoRepository) Create(ctx context.Context, review model.ProductReview) (model.ProductReview, error) {
	now := time.Now().UTC()
	tags := review.Tags
	if tags == nil {
		tags = []string{}
	}

	doc := reviewDocument{
		ProductID: review.ProductID,
		UserID:    review.UserID,
		Username:  review.Username,
		Rating:    review.Rating,
		Comment:   review.Comment,
		Tags:      tags,
		CreatedAt: now,
		UpdatedAt: now,
	}

	res, err := r.coll.InsertOne(ctx, doc)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return model.ProductReview{}, ErrReviewDuplicate
		}
		return model.ProductReview{}, fmt.Errorf("create review: %w", err)
	}

	oid, ok := res.InsertedID.(bson.ObjectID)
	if !ok {
		return model.ProductReview{}, fmt.Errorf("create review: tipe id tidak terduga %T", res.InsertedID)
	}
	doc.ID = oid
	return doc.toModel(), nil
}

func (r *reviewMongoRepository) ListByProduct(ctx context.Context, productID int64, afterID string, limit int) ([]model.ProductReview, bool, error) {
	if limit <= 0 {
		limit = 20
	}

	filter := bson.D{{Key: "product_id", Value: productID}}
	if afterID != "" {
		oid, err := bson.ObjectIDFromHex(afterID)
		if err != nil {
			return nil, false, ErrInvalidReviewCursor
		}
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$lt", Value: oid}}})
	}

	findOpts := options.Find().
		SetSort(bson.D{{Key: "_id", Value: -1}}).
		SetLimit(int64(limit + 1))

	cur, err := r.coll.Find(ctx, filter, findOpts)
	if err != nil {
		return nil, false, fmt.Errorf("list reviews: %w", err)
	}
	defer cur.Close(ctx)

	var docs []reviewDocument
	if err := cur.All(ctx, &docs); err != nil {
		return nil, false, fmt.Errorf("list reviews: %w", err)
	}

	hasMore := len(docs) > limit
	if hasMore {
		docs = docs[:limit]
	}

	reviews := make([]model.ProductReview, 0, len(docs))
	for _, d := range docs {
		reviews = append(reviews, d.toModel())
	}
	return reviews, hasMore, nil
}