package webdav

import "net/http"

type webDAVOperation struct {
	method string
	err    error
}

func (qq *webDAVOperation) isRead() bool {
	return isWebDAVReadMethod(qq.method)
}

func isWebDAVReadMethod(method string) bool {
	return method == "PROPFIND" || method == http.MethodGet || method == http.MethodHead
}
