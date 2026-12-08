package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	quotesv1 "currencyquote/pkg/quotes/v1"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// NewGateway - регистрирует сгенерированные обработчики и правила HTTP API
func NewGateway(
	ctx context.Context,
	server quotesv1.QuotesServiceServer,
	maxBody int64,
	timeout time.Duration,
) (http.Handler, error) {
	marshaler := &runtime.JSONPb{
		MarshalOptions: protojson.MarshalOptions{
			UseProtoNames: true,
		},
		UnmarshalOptions: protojson.UnmarshalOptions{
			DiscardUnknown: false,
		},
	}

	mux := runtime.NewServeMux(
		runtime.WithMarshalerOption(runtime.MIMEWildcard, marshaler),
		runtime.WithIncomingHeaderMatcher(headerMatcher),
		runtime.WithMetadata(requestMetadata),
		runtime.WithForwardResponseOption(updateResponse),
	)

	if err := quotesv1.RegisterQuotesServiceHandlerServer(ctx, mux, server); err != nil {
		return nil, err
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCtx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		r = r.WithContext(callCtx)

		if r.Body != nil {
			defer r.Body.Close()

			body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			if int64(len(body)) > maxBody {
				writeError(w, http.StatusRequestEntityTooLarge, 8, "request body exceeds size limit")

				return
			}

			if err != nil {
				writeError(w, http.StatusBadRequest, 3, "cannot read request body")

				return
			}

			if r.Method == http.MethodPost && !json.Valid(body) {
				writeError(w, http.StatusBadRequest, 3, "body must contain one JSON value")

				return
			}

			r.Body = io.NopCloser(bytes.NewReader(body))
		}

		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	}), nil
}

// headerMatcher - запрещает передачу произвольных метаданных через HTTP-заголовки
func headerMatcher(_ string) (string, bool) {
	return "", false
}

// requestMetadata - передаёт в метаданные только разрешённый заголовок идемпотентности
func requestMetadata(_ context.Context, r *http.Request) metadata.MD {
	md := metadata.MD{}

	if values, ok := r.Header[http.CanonicalHeaderKey("Idempotency-Key")]; ok {
		md["idempotency-key"] = values
	}

	return md
}

// updateResponse - выставляет статус принятия и адрес результата для новых и повторных операций
func updateResponse(ctx context.Context, w http.ResponseWriter, message proto.Message) error {
	method, _ := runtime.RPCMethod(ctx)

	if strings.HasSuffix(method, "/Update") {
		if op, ok := message.(*quotesv1.Operation); ok {
			w.Header().Set("Location", "/by-id?id="+op.GetId())
			w.WriteHeader(http.StatusAccepted)
		}
	}

	return nil
}

// writeError - возвращает ошибку в формате gateway до разбора protobuf-запроса
func writeError(w http.ResponseWriter, statusCode, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	response := struct {
		Code    int      `json:"code"`
		Message string   `json:"message"`
		Details []string `json:"details"`
	}{
		Code:    code,
		Message: message,
		Details: []string{},
	}

	_ = json.NewEncoder(w).Encode(response)
}
