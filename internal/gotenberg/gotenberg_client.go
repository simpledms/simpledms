package gotenberg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/simpledms/simpledms/model/tenant/previewconversion"
)

const (
	gotenbergRequestTimeout = 2 * time.Minute
	gotenbergResponseLimit  = 256 * 1024 * 1024
)

const (
	FailureCategoryNetwork          = "network"
	FailureCategoryTimeout          = "timeout"
	FailureCategoryService          = "service_unavailable"
	FailureCategoryRejected         = "converter_rejected"
	FailureCategoryInvalidResponse  = "invalid_response"
	FailureCategorySourceUnreadable = "source_unreadable"
)

type GotenbergClient struct {
	baseURL          string
	httpClient       *http.Client
	maxResponseBytes int64
}

func NewGotenbergClient(rawURL string) (*GotenbergClient, error) {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Gotenberg URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Gotenberg URL")
	}

	return &GotenbergClient{
		baseURL: rawURL,
		httpClient: &http.Client{
			Timeout: gotenbergRequestTimeout,
		},
		maxResponseBytes: gotenbergResponseLimit,
	}, nil
}

func IsValidGotenbergURL(rawURL string) bool {
	_, err := NewGotenbergClient(rawURL)
	return err == nil
}

// Health returns an error if Gotenberg or one of its modules (Chromium, LibreOffice) is down.
func (qq *GotenbergClient) Health(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, qq.baseURL+"/health", nil)
	if err != nil {
		return err
	}

	response, err := qq.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("gotenberg request failed: %w", err)
	}
	_ = response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("gotenberg health check failed with status %d", response.StatusCode)
	}

	return nil
}

func (qq *GotenbergClient) Convert(
	ctx context.Context,
	classification *previewconversion.Classification,
	source io.Reader,
) (io.ReadCloser, error) {
	pipeReader, pipeWriter := io.Pipe()
	multipartWriter := multipart.NewWriter(pipeWriter)
	writerDone := make(chan error, 1)
	go func() {
		err := writeConversionMultipart(multipartWriter, pipeWriter, classification, source)
		writerDone <- err
	}()

	requestContext, cancel := context.WithTimeout(ctx, gotenbergRequestTimeout)
	requestURL := qq.baseURL + path.Clean("/"+classification.Route)
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, requestURL, pipeReader)
	if err != nil {
		cancel()
		_ = pipeReader.CloseWithError(err)
		return nil, &ConversionError{Category: FailureCategoryNetwork, Retryable: true, Err: err}
	}

	contentType := multipartWriter.FormDataContentType()
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Gotenberg-Output-Filename", classification.OutputFilename)

	response, err := qq.httpClient.Do(request)
	if err != nil {
		cancel()
		_ = pipeReader.CloseWithError(err)
		category := FailureCategoryNetwork
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(requestContext.Err(), context.DeadlineExceeded) {
			category = FailureCategoryTimeout
		}
		var netError net.Error
		if errors.As(err, &netError) && netError.Timeout() {
			category = FailureCategoryTimeout
		}
		return nil, &ConversionError{Category: category, Retryable: true, Err: err}
	}

	traceID := response.Header.Get("Gotenberg-Trace-Id")
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_ = response.Body.Close()
		cancel()
		_ = pipeReader.CloseWithError(errors.New("gotenberg rejected the request"))
		return nil, &ConversionError{
			Category:  FailureCategoryRejected,
			Retryable: response.StatusCode >= http.StatusInternalServerError || response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusTooManyRequests,
			Status:    response.StatusCode,
			TraceID:   traceID,
		}
	}

	contentType = strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if contentType != "application/pdf" {
		_ = response.Body.Close()
		cancel()
		_ = pipeReader.CloseWithError(errors.New("gotenberg returned an invalid content type"))
		return nil, &ConversionError{
			Category: FailureCategoryInvalidResponse,
			TraceID:  traceID,
			Err:      fmt.Errorf("unexpected Gotenberg content type %q", contentType),
		}
	}

	return &pdfResponseReader{
		body:       response.Body,
		cancel:     cancel,
		maxBytes:   qq.maxResponseBytes,
		traceID:    traceID,
		writerDone: writerDone,
	}, nil
}

func writeConversionMultipart(
	writer *multipart.Writer,
	pipeWriter *io.PipeWriter,
	classification *previewconversion.Classification,
	source io.Reader,
) error {
	writeFile := func(filename string, content io.Reader) error {
		part, err := writer.CreateFormFile("files", filename)
		if err != nil {
			return err
		}
		_, err = io.Copy(part, content)
		return err
	}

	var err error
	switch classification.Family {
	case previewconversion.FamilyHTML, previewconversion.FamilyOffice:
		err = writeFile(classification.InputFilename, source)
	case previewconversion.FamilyMarkdown:
		err = writeFile("index.html", strings.NewReader(`<!doctype html>
<html><head><meta charset="utf-8"><title>Preview</title></head><body>{{ toHTML "source.md" }}</body></html>`))
		if err == nil {
			err = writeFile("source.md", source)
		}
	default:
		err = fmt.Errorf("unsupported preview conversion family %q", classification.Family)
	}
	if err == nil {
		err = writer.Close()
	}
	if err != nil {
		_ = pipeWriter.CloseWithError(err)
		return err
	}
	return pipeWriter.Close()
}
