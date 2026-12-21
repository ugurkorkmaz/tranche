package api

import (
	"fmt"
	"net/http"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"

	openapispec "github.com/ugurkorkmaz/tranche/gen/openapi"
)

// swaggerUIDocument renders the generated OpenAPI document with Swagger UI.
// The viewer assets come from a pinned CDN package. The spec itself is served
// by this process at /openapi.json, so the API works without the viewer.
const swaggerUIDocument = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Tranche API docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui-bundle.js"></script>
  <script>
    window.addEventListener("load", function () {
      window.ui = SwaggerUIBundle({
        url: "/openapi.json",
        dom_id: "#swagger-ui",
        deepLinking: true,
        persistAuthorization: true,
        docExpansion: "list"
      });
    });
  </script>
</body>
</html>
`

func registerDocsRoutes(mux *runtime.ServeMux) error {
	if err := mux.HandlePath(http.MethodGet, "/openapi.json", func(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(openapispec.Spec)
	}); err != nil {
		return fmt.Errorf("api: register openapi route: %w", err)
	}
	if err := mux.HandlePath(http.MethodGet, "/docs", func(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(swaggerUIDocument))
	}); err != nil {
		return fmt.Errorf("api: register docs route: %w", err)
	}
	return nil
}
