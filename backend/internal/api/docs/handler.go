package docsapi

import (
	"embed"
	"net/http"
)

//go:embed openapi.json
var specFS embed.FS

// Handler serves the OpenAPI 3.0.3 specification and interactive Swagger UI.
type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

// OpenAPIJSON serves the complete OpenAPI 3.0.3 specification document.
func (h *Handler) OpenAPIJSON(w http.ResponseWriter, r *http.Request) {
	data, err := specFS.ReadFile("openapi.json")
	if err != nil {
		http.Error(w, "openapi spec not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// SwaggerUI serves an interactive Swagger UI page pointing to /api/docs/openapi.json.
func (h *Handler) SwaggerUI(w http.ResponseWriter, r *http.Request) {
	const html = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <title>RecoverX SaaS API — OpenAPI / Swagger</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = function() {
      SwaggerUIBundle({
        url: "/api/docs/openapi.json",
        dom_id: "#swagger-ui",
        deepLinking: true,
        persistAuthorization: true
      });
    };
  </script>
</body>
</html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}
