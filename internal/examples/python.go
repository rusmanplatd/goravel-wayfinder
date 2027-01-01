package examples

import (
	"fmt"
	"strings"
)

func buildPythonRequestsExamples(in Input, sample SampleContext) []Example {
	pkg := derivePythonPackage(in, "wayfinder_client")

	// 01_quickstart.py
	quickstart := fmt.Sprintf(`# 01 - Quickstart: configure WayfinderClient (psf/requests)
from %s.wayfinder import WayfinderClient, configure_wayfinder_http

client = WayfinderClient(
    base_url="http://localhost:3000",
    headers={
        "Accept": "application/json",
        "Authorization": "Bearer <your-token>",
    },
    timeout=15.0,
)

# Or configure the shared module-level singleton:
configure_wayfinder_http(base_url="http://localhost:3000", timeout=15.0)

print("Wayfinder Python (requests) client configured for:", client.base_url)
`, pkg)

	// 02_routes_and_urls.py (offline-runnable in Pyodide)
	routesCode := fmt.Sprintf(`# 02 - Route & URL Helpers (runs offline in Pyodide playground)
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    build_query_string,
    join_url,
)

# List endpoint: %s %s
list_url = "%s" + build_query_string(RouteQueryOptions(query={"page": 2, "limit": 20}))
list_route = RouteDefinition(url=list_url, method=HttpMethod.GET)
print("List route:", list_route)
print("Resolved URL:", join_url("http://localhost:3000", list_route.url))

# Detail endpoint: %s %s
detail_route = RouteDefinition(url="%s", method=HttpMethod.GET)
print("Detail route:", detail_route)

# Named route: %s
print("Named route URL:", "%s")
`, pkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	// 03_http_requests.py
	httpCode := fmt.Sprintf(`# 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    WayfinderClient,
    build_query_string,
)

BASE_URL = os.environ.get("WAYFINDER_BASE_URL", "")

with WayfinderClient(base_url=BASE_URL) as client:
    # 1. GET list: %s %s
    list_url = "%s" + build_query_string(RouteQueryOptions(query={"page": 1}))
    items = client.request(RouteDefinition(url=list_url, method=HttpMethod.GET))
    print("List:", items)

    # 2. GET detail: %s %s
    item = client.request(RouteDefinition(url="%s", method=HttpMethod.GET))
    print("Detail:", item)

    # 3. %s create: %s
    created = client.request(
        RouteDefinition(url="%s", method=HttpMethod.%s),
        body={"title": "Hello Wayfinder"},
    )
    print("Created:", created)

    # 4. %s update: %s
    updated = client.request(
        RouteDefinition(url="%s", method=HttpMethod.%s),
        body={"title": "Updated Title"},
    )
    print("Updated:", updated)

    # 5. %s delete: %s
    client.request(RouteDefinition(url="%s", method=HttpMethod.%s))
    print("Deleted successfully")
`, pkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, pyHttpMethod(sample.Create.Method),
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, pyHttpMethod(sample.Update.Method),
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, pyHttpMethod(sample.Delete.Method))

	// 04_error_handling.py
	errCode := fmt.Sprintf(`# 04 - Error Handling: catching WayfinderHttpError & 422 validation errors
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, WayfinderHttpError

client = WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", ""))

try:
    client.request(RouteDefinition(url="%s", method=HttpMethod.%s), body={})
except WayfinderHttpError as exc:
    print(f"HTTP {exc.status_code}: {exc.message}")
    if exc.status_code == 422 and exc.validation_errors:
        print("Validation errors:", exc.validation_errors)
`, pkg, sample.Create.SampleURL, pyHttpMethod(sample.Create.Method))

	// 05_session_and_models.py
	modelHint := sample.SampleModel
	if modelHint == "" {
		modelHint = "Post"
	}
	extraCode := fmt.Sprintf(`# 05 - Custom requests.Session & Pydantic v2 Model Decoding
import requests
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient

session = requests.Session()
session.headers.update({"X-App-Client": "wayfinder-python"})

with WayfinderClient(base_url="http://localhost:3000", session=session, timeout=10.0) as client:
    # Generated Pydantic v2 models live under %s.types (e.g. %s).
    # Pass response_type=%s to decode JSON responses into typed models:
    # result = client.request(RouteDefinition(url="%s", method=HttpMethod.GET), response_type=%s)
    print("Configured custom requests.Session with headers:", dict(session.headers))
`, pkg, pkg, modelHint, modelHint, sample.Detail.SampleURL, modelHint)

	return []Example{
		makeExample("quickstart", "01_quickstart.py", "Quickstart & Client Setup", "Initialize `WayfinderClient` with base URL, default headers, and request timeout.", "python", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.py", "Route & URL Helpers", "Build `RouteDefinition` objects, query strings, and joined URLs (runs offline in Pyodide).", "python", routesCode, true),
		makeExample("http-requests", "03_http_requests.py", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` requests using a `WayfinderClient` context manager.", "python", httpCode, false),
		makeExample("error-handling", "04_error_handling.py", "Error Handling & 422 Validation", "Catch `WayfinderHttpError` to inspect HTTP status codes and Goravel 422 validation errors.", "python", errCode, false),
		makeExample("session-models", "05_session_and_models.py", "Custom requests.Session & Pydantic v2 Models", "Reuse a configured `requests.Session` and decode responses into generated Pydantic v2 models.", "python", extraCode, true),
	}
}

func buildPythonAiohttpExamples(in Input, sample SampleContext) []Example {
	pkg := derivePythonPackage(in, "wayfinder_aiohttp_client")

	// 01_quickstart.py
	quickstart := fmt.Sprintf(`# 01 - Quickstart: configure async WayfinderClient (aiohttp)
# Top-level await is supported in the Pyodide playground.
from %s.wayfinder import WayfinderClient

async def main() -> None:
    async with WayfinderClient(
        base_url="http://localhost:3000",
        headers={
            "Accept": "application/json",
            "Authorization": "Bearer <your-token>",
        },
        timeout=15.0,
    ) as client:
        print("Wayfinder Python (aiohttp) client configured for:", client.base_url)

await main()
`, pkg)

	// 02_routes_and_urls.py (offline-runnable in Pyodide with top-level await)
	routesCode := fmt.Sprintf(`# 02 - Route & URL Helpers (runs offline in Pyodide playground)
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    build_query_string,
    join_url,
)

async def main() -> None:
    # List endpoint: %s %s
    list_url = "%s" + build_query_string(RouteQueryOptions(query={"page": 2, "limit": 20}))
    list_route = RouteDefinition(url=list_url, method=HttpMethod.GET)
    print("List route:", list_route)
    print("Resolved URL:", join_url("http://localhost:3000", list_route.url))

    # Detail endpoint: %s %s
    detail_route = RouteDefinition(url="%s", method=HttpMethod.GET)
    print("Detail route:", detail_route)

    # Named route: %s
    print("Named route URL:", "%s")

await main()
`, pkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	// 03_http_requests.py
	httpCode := fmt.Sprintf(`# 03 - Reading & Mutating Data (async GET, POST, PUT/PATCH, DELETE)
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    WayfinderClient,
    build_query_string,
)

BASE_URL = os.environ.get("WAYFINDER_BASE_URL", "")

async def main() -> None:
    async with WayfinderClient(base_url=BASE_URL) as client:
        # 1. GET list: %s %s
        list_url = "%s" + build_query_string(RouteQueryOptions(query={"page": 1}))
        items = await client.request(RouteDefinition(url=list_url, method=HttpMethod.GET))
        print("List:", items)

        # 2. GET detail: %s %s
        item = await client.request(RouteDefinition(url="%s", method=HttpMethod.GET))
        print("Detail:", item)

        # 3. %s create: %s
        created = await client.request(
            RouteDefinition(url="%s", method=HttpMethod.%s),
            body={"title": "Hello Wayfinder"},
        )
        print("Created:", created)

        # 4. %s update: %s
        updated = await client.request(
            RouteDefinition(url="%s", method=HttpMethod.%s),
            body={"title": "Updated Title"},
        )
        print("Updated:", updated)

        # 5. %s delete: %s
        await client.request(RouteDefinition(url="%s", method=HttpMethod.%s))
        print("Deleted successfully")

await main()
`, pkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, pyHttpMethod(sample.Create.Method),
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, pyHttpMethod(sample.Update.Method),
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, pyHttpMethod(sample.Delete.Method))

	// 04_error_handling.py
	errCode := fmt.Sprintf(`# 04 - Error Handling: catching WayfinderHttpError & 422 validation errors
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, WayfinderHttpError

async def main() -> None:
    async with WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", "")) as client:
        try:
            await client.request(RouteDefinition(url="%s", method=HttpMethod.%s), body={})
        except WayfinderHttpError as exc:
            print(f"HTTP {exc.status_code}: {exc.message}")
            if exc.status_code == 422 and exc.validation_errors:
                print("Validation errors:", exc.validation_errors)

await main()
`, pkg, sample.Create.SampleURL, pyHttpMethod(sample.Create.Method))

	// 05_concurrent_requests.py
	extraCode := fmt.Sprintf(`# 05 - Concurrent Requests with asyncio.gather
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import asyncio
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient

async def main() -> None:
    async with WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", ""), timeout=10.0) as client:
        list_task = client.request(RouteDefinition(url="%s", method=HttpMethod.GET))
        detail_task = client.request(RouteDefinition(url="%s", method=HttpMethod.GET))
        list_res, detail_res = await asyncio.gather(list_task, detail_task)
        print("Concurrent list:", list_res)
        print("Concurrent detail:", detail_res)

await main()
`, pkg, sample.List.SampleURL, sample.Detail.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.py", "Quickstart & Async Client Setup", "Open an async `WayfinderClient` (`async with`) with base URL, default headers, and timeout.", "python", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.py", "Route & URL Helpers", "Build `RouteDefinition` objects and query strings asynchronously (runs offline in Pyodide).", "python", routesCode, true),
		makeExample("http-requests", "03_http_requests.py", "Reading & Mutating Data (Async GET / POST / PUT / DELETE)", "Await typed `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` calls using `aiohttp`.", "python", httpCode, false),
		makeExample("error-handling", "04_error_handling.py", "Error Handling & 422 Validation", "Catch `WayfinderHttpError` in async flows and inspect 422 validation errors.", "python", errCode, false),
		makeExample("concurrent-requests", "05_concurrent_requests.py", "Concurrent Requests with asyncio.gather", "Fan out multiple independent API calls concurrently over a shared `aiohttp.ClientSession`.", "python", extraCode, false),
	}
}

func derivePythonPackage(in Input, fallback string) string {
	pkg := strings.TrimSpace(in.Options.PackageName)
	if pkg == "" {
		pkg = fallback
	}
	return strings.ReplaceAll(pkg, "-", "_")
}

func pyHttpMethod(m string) string {
	switch strings.ToUpper(strings.TrimSpace(m)) {
	case "POST":
		return "POST"
	case "PUT":
		return "PUT"
	case "PATCH":
		return "PATCH"
	case "DELETE":
		return "DELETE"
	default:
		return "GET"
	}
}
