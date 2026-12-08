package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"currencyquote/internal/quote"
)

// Client - HTTP-клиент Frankfurter v2 с ограничением времени и размера ответа
type Client struct {
	client   *http.Client
	endpoint string
	maxBytes int64
}

// observation - читает числовой токен без преобразования во float64
type observation struct {
	Base  string      `json:"base"`
	Quote string      `json:"quote"`
	Date  string      `json:"date"`
	Rate  json.Number `json:"rate"`
}

// New - создаёт поставщика с переданным HTTP-клиентом и адресом получения курсов
func New(client *http.Client, endpoint string, maxBytes int64) *Client {
	return &Client{
		client:   client,
		endpoint: endpoint,
		maxBytes: maxBytes,
	}
}

// Fetch - получает и проверяет курс для пары, уже проверенной сервисом
func (c *Client) Fetch(ctx context.Context, pair string) (quote.Rate, error) {
	baseCurrency, quoteCurrency, _ := strings.Cut(pair, "/")
	u, err := url.Parse(c.endpoint)
	if err != nil {
		return quote.Rate{}, fmt.Errorf("parse provider endpoint: %w", err)
	}

	query := u.Query()
	query.Set("base", baseCurrency)
	query.Set("quotes", quoteCurrency)
	u.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return quote.Rate{}, fmt.Errorf("build provider request: %w", err)
	}

	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return quote.Rate{}, fmt.Errorf("request rate: %w", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return quote.Rate{}, fmt.Errorf("provider HTTP status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if err != nil {
		return quote.Rate{}, fmt.Errorf("read provider response: %w", err)
	}

	if int64(len(body)) > c.maxBytes {
		return quote.Rate{}, errors.New("provider response exceeds size limit")
	}

	var observations []observation

	if err := json.Unmarshal(body, &observations); err != nil {
		return quote.Rate{}, fmt.Errorf("decode provider response: %w", err)
	}

	if len(observations) != 1 || observations[0].Base != baseCurrency || observations[0].Quote != quoteCurrency {
		return quote.Rate{}, errors.New("provider response does not match requested pair")
	}

	rate := quote.Rate{
		Price: observations[0].Rate.String(),
		Date:  observations[0].Date,
	}

	if err := quote.ValidateRate(rate); err != nil {
		return quote.Rate{}, err
	}

	return rate, nil
}
