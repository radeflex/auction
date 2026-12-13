package api

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed openapi.json
var OpenAPI []byte

//go:embed swagger/*
var swaggerFiles embed.FS

func SwaggerHandler() http.Handler {
	files, err := fs.Sub(swaggerFiles, "swagger")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(files))
}
