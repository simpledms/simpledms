package server

import (
	"net/http/httptest"
)

// slowDownloadClient runs whileReading when it receives the first content of a response.
type slowDownloadClient struct {
	*httptest.ResponseRecorder
	whileReading func()
}

func (qq *slowDownloadClient) Write(p []byte) (int, error) {
	if qq.whileReading != nil {
		whileReading := qq.whileReading
		qq.whileReading = nil
		whileReading()
	}
	return qq.ResponseRecorder.Write(p)
}
