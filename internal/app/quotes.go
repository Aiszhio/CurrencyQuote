package app

import (
	"context"
	"errors"
	"log/slog"

	"currencyquote/internal/quote"
	quotesv1 "currencyquote/pkg/quotes/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// QuoteService - бизнес-операции, необходимые protobuf-обработчикам
type QuoteService interface {
	// Update - сохраняет заявку с необязательным клиентским ключом
	Update(context.Context, string, string) (quote.Operation, error)

	// ByID - возвращает операцию по её идентификатору
	ByID(context.Context, string) (quote.Operation, error)

	// ByPair - возвращает последний успешный результат пары
	ByPair(context.Context, string) (quote.Operation, error)
}

// Quotes - реализует сгенерированный сервис и преобразует транспортные данные
type Quotes struct {
	quotesv1.UnimplementedQuotesServiceServer

	service QuoteService
	log     *slog.Logger
}

// NewQuotes - принимает бизнес-сервис и логгер транспортных ошибок
func NewQuotes(service QuoteService, log *slog.Logger) *Quotes {
	return &Quotes{
		service: service,
		log:     log,
	}
}

// Update - передаёт необязательный ключ из метаданных gateway при сохранении заявки
func (q *Quotes) Update(ctx context.Context, request *quotesv1.UpdateRequest) (*quotesv1.Operation, error) {
	key := ""

	if md, ok := metadata.FromIncomingContext(ctx); ok {
		keys := md.Get("idempotency-key")

		if len(keys) > 1 || len(keys) == 1 && keys[0] == "" {
			return nil, status.Error(codes.InvalidArgument, "provide one nonempty Idempotency-Key")
		}

		if len(keys) == 1 {
			key = keys[0]
		}
	}

	op, err := q.service.Update(ctx, request.GetPair(), key)
	return q.response(ctx, op, err)
}

// ByID - возвращает состояние и неизменяемый результат отдельной операции
func (q *Quotes) ByID(ctx context.Context, request *quotesv1.ByIDRequest) (*quotesv1.Operation, error) {
	op, err := q.service.ByID(ctx, request.GetId())
	return q.response(ctx, op, err)
}

// ByPair - возвращает последний сохранённый успех для направленной пары
func (q *Quotes) ByPair(ctx context.Context, request *quotesv1.ByPairRequest) (*quotesv1.Operation, error) {
	op, err := q.service.ByPair(ctx, request.GetPair())
	return q.response(ctx, op, err)
}

// response - преобразует бизнес-ошибки и заполняет доступные поля результата
func (q *Quotes) response(ctx context.Context, op quote.Operation, err error) (*quotesv1.Operation, error) {
	if err != nil {
		switch {
		case errors.Is(err, quote.ErrInvalid):
			return nil, status.Error(codes.InvalidArgument, err.Error())

		case errors.Is(err, quote.ErrNotFound):
			return nil, status.Error(codes.NotFound, "operation or successful quote not found")

		case errors.Is(err, quote.ErrConflict):
			return nil, status.Error(codes.AlreadyExists, quote.ErrConflict.Error())

		case errors.Is(err, context.Canceled):
			return nil, status.Error(codes.Canceled, "request canceled")

		default:
			q.log.ErrorContext(ctx, "quote request failed", "error", err)

			return nil, status.Error(codes.Unavailable, quote.ErrUnavailable.Error())
		}
	}

	result := &quotesv1.Operation{
		Id:        op.ID,
		Pair:      op.Pair,
		Status:    op.Status,
		CreatedAt: timestamppb.New(op.CreatedAt),
	}

	if op.Status == "succeeded" {
		result.Price = &op.Price
		result.ProviderDate = &op.ProviderDate

		if op.UpdatedAt != nil {
			result.UpdatedAt = timestamppb.New(*op.UpdatedAt)
		}
	}

	if op.Status == "failed" {
		result.Failure = &op.Failure
	}

	return result, nil
}
