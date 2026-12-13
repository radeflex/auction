/* Swagger UI assets are served locally by the Go binary. */
(async function () {
  "use strict";
  let csrf = "";
  const response = await fetch("/openapi.json", { credentials: "same-origin" });
  if (!response.ok) throw new Error("Cannot load OpenAPI: " + response.status);
  const spec = await response.json();
  spec.servers = [{ url: window.location.origin }];
  window.ui = SwaggerUIBundle({
    spec,
    dom_id: "#swagger-ui",
    deepLinking: true,
    validatorUrl: null,
    persistAuthorization: false,
    withCredentials: true,
    requestInterceptor(request) {
      const local = new URL(request.url, window.location.origin).origin === window.location.origin;
      if (local && csrf && !/^(GET|HEAD|OPTIONS)$/i.test(request.method)) {
        request.headers = request.headers || {};
        request.headers["X-CSRF-Token"] = csrf;
      }
      return request;
    },
    responseInterceptor(response) {
      let body = response.obj || response.body || response.data || response.text;
      if (typeof body === "string") {
        try { body = JSON.parse(body); }
        catch (_) { body = null; }
      }
      if (body && typeof body.csrf_token === "string") csrf = body.csrf_token;
      return response;
    }
  });
})().catch(function (error) {
  document.getElementById("swagger-ui").textContent = "Ошибка загрузки документации: " + error.message;
});
