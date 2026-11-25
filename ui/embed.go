// Package ui embeds the browser-based Kenya FHIR Integration Studio HTML interface.
package ui

import _ "embed"

// IndexHTML holds the embedded Visual Mapping Studio and DHA Profile Browser HTML page.
//
//go:embed index.html
var IndexHTML string
