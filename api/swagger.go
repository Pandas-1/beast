package api

import (
	_ "embed"

	"github.com/swaggo/swag"
)

//go:embed docs/swagger.json
var embeddedSwaggerJSON string

type embeddedSwaggerDoc struct{}

func (embeddedSwaggerDoc) ReadDoc() string {
	return embeddedSwaggerJSON
}

func init() {
	swag.Register(swag.Name, embeddedSwaggerDoc{})
}
