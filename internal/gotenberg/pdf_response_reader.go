package gotenberg

import (
	"bytes"
	"context"
	"errors"
	"io"
)

type pdfResponseReader struct {
	body       io.ReadCloser
	cancel     context.CancelFunc
	maxBytes   int64
	bytesRead  int64
	prefix     []byte
	prefixPos  int
	validated  bool
	traceID    string
	writerDone <-chan error
}

func (qq *pdfResponseReader) Read(p []byte) (int, error) {
	if !qq.validated {
		qq.prefix = make([]byte, 5)
		_, err := io.ReadFull(qq.body, qq.prefix)
		if err != nil {
			return 0, &ConversionError{Category: FailureCategoryInvalidResponse, TraceID: qq.traceID, Err: err}
		}
		if !bytes.Equal(qq.prefix, []byte("%PDF-")) {
			return 0, &ConversionError{
				Category: FailureCategoryInvalidResponse,
				TraceID:  qq.traceID,
				Err:      errors.New("gotenberg response is not a PDF"),
			}
		}
		qq.validated = true
	}

	if qq.prefixPos < len(qq.prefix) {
		n := copy(p, qq.prefix[qq.prefixPos:])
		qq.prefixPos += n
		qq.bytesRead += int64(n)
		return n, nil
	}

	if qq.bytesRead >= qq.maxBytes {
		return 0, &ConversionError{
			Category: FailureCategoryInvalidResponse,
			TraceID:  qq.traceID,
			Err:      errors.New("gotenberg response exceeds the configured size limit"),
		}
	}
	remaining := qq.maxBytes - qq.bytesRead
	if int64(len(p)) > remaining {
		p = p[:int(remaining)]
	}
	n, err := qq.body.Read(p)
	qq.bytesRead += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, &ConversionError{Category: FailureCategoryInvalidResponse, TraceID: qq.traceID, Err: err}
	}
	if err == io.EOF && qq.bytesRead <= 5 {
		return n, &ConversionError{
			Category: FailureCategoryInvalidResponse,
			TraceID:  qq.traceID,
			Err:      errors.New("gotenberg response is empty"),
		}
	}
	if err == io.EOF {
		return n, err
	}
	return n, nil
}

func (qq *pdfResponseReader) Close() error {
	qq.cancel()
	if err := qq.body.Close(); err != nil {
		return err
	}
	if qq.writerDone != nil {
		if err := <-qq.writerDone; err != nil {
			return &ConversionError{Category: FailureCategorySourceUnreadable, Err: err}
		}
	}
	return nil
}
