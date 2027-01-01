package examples

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/pythonshared"
)

type pyActionRef struct {
	modPath  string
	funcName string
}

func resolvePyActionRef(basePkg string, sr SampleRoute, actionFiles []string, skipActions bool) *pyActionRef {
	if skipActions || sr.IsFallback || sr.Route == nil || sr.Route.Handler == nil {
		return nil
	}
	h := sr.Route.Handler
	ctrl := h.Controller
	if ctrl == "" {
		ctrl = pythonshared.ToPascalCase(filepath.Base(h.PackagePath)) + "Actions"
	} else {
		ctrl = pythonshared.ToPascalCase(ctrl)
	}
	origMethod := h.OriginalMethod
	if origMethod == "" {
		origMethod = h.Method
	}
	funcName := pythonshared.ToSnakeCase(origMethod)
	if ctrl == "" || funcName == "" {
		return nil
	}

	pkgMod := pythonshared.ModulePathForRelDir(basePkg, "actions", h.PackagePath)
	modName := pythonshared.SanitizeModuleSegment(ctrl)
	fullMod := pkgMod + "." + modName
	expectedRel := "src/" + pythonshared.ModuleToDir(pkgMod) + "/" + modName + ".py"

	found := false
	for _, f := range actionFiles {
		if f == expectedRel {
			found = true
			break
		}
	}
	if !found {
		return nil
	}

	return &pyActionRef{
		modPath:  fullMod,
		funcName: funcName,
	}
}

type pyImportSet struct {
	byMod      map[string][]string
	usedLocals map[string]bool
	byKey      map[string]string
}

func newPyImportSet() *pyImportSet {
	return &pyImportSet{
		byMod:      make(map[string][]string),
		usedLocals: make(map[string]bool),
		byKey:      make(map[string]string),
	}
}

func (p *pyImportSet) add(modPath, sym, fallbackAlias string) string {
	if modPath == "" || sym == "" {
		return ""
	}
	key := modPath + "#" + sym
	if existing, ok := p.byKey[key]; ok {
		return existing
	}
	local := sym
	if p.usedLocals[local] {
		local = fallbackAlias
		for i := 2; p.usedLocals[local]; i++ {
			local = fmt.Sprintf("%s_%d", fallbackAlias, i)
		}
	}
	p.usedLocals[local] = true
	p.byKey[key] = local
	if local == sym {
		p.byMod[modPath] = append(p.byMod[modPath], sym)
	} else {
		p.byMod[modPath] = append(p.byMod[modPath], fmt.Sprintf("%s as %s", sym, local))
	}
	return local
}

func (p *pyImportSet) render() string {
	if len(p.byMod) == 0 {
		return ""
	}
	mods := make([]string, 0, len(p.byMod))
	for m := range p.byMod {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	var b strings.Builder
	for _, m := range mods {
		syms := p.byMod[m]
		sort.Strings(syms)
		b.WriteString(fmt.Sprintf("from %s import %s\n", m, strings.Join(syms, ", ")))
	}
	return b.String()
}

func pyActionCallArgs(sr SampleRoute, optionsExpr string) string {
	args := make([]string, 0, len(sr.Params)+1)
	for _, p := range sr.Params {
		if p.IsNumeric {
			args = append(args, p.SampleValue)
		} else {
			args = append(args, fmt.Sprintf("%q", p.SampleValue))
		}
	}
	if optionsExpr != "" {
		args = append(args, "options="+optionsExpr)
	}
	return strings.Join(args, ", ")
}

func pyBuildRouteURLExpr(sr SampleRoute, optionsExpr string) string {
	paramExpr := "None"
	if len(sr.Params) > 0 {
		parts := make([]string, 0, len(sr.Params))
		for _, p := range sr.Params {
			if p.IsNumeric {
				parts = append(parts, fmt.Sprintf("%q: %s", p.Name, p.SampleValue))
			} else {
				parts = append(parts, fmt.Sprintf("%q: %q", p.Name, p.SampleValue))
			}
		}
		paramExpr = "{" + strings.Join(parts, ", ") + "}"
	}
	if optionsExpr != "" {
		return fmt.Sprintf("build_route_url(%q, %s, %s)", sr.TemplateURL, paramExpr, optionsExpr)
	}
	if paramExpr == "None" {
		return fmt.Sprintf("build_route_url(%q)", sr.TemplateURL)
	}
	return fmt.Sprintf("build_route_url(%q, %s)", sr.TemplateURL, paramExpr)
}

func pyRouteExpr(localRouteFn string, sr SampleRoute, optionsExpr string) string {
	if localRouteFn != "" {
		return fmt.Sprintf("%s(%s)", localRouteFn, pyActionCallArgs(sr, optionsExpr))
	}
	return fmt.Sprintf("RouteDefinition(url=%s, method=HttpMethod.%s)", pyBuildRouteURLExpr(sr, optionsExpr), pyHttpMethod(sr.Method))
}

func pyURLExpr(localURLFn string, sr SampleRoute, optionsExpr string) string {
	if localURLFn != "" {
		return fmt.Sprintf("%s(%s)", localURLFn, pyActionCallArgs(sr, optionsExpr))
	}
	return pyBuildRouteURLExpr(sr, optionsExpr)
}

func buildPythonRequestsExamples(in Input, sample SampleContext) []Example {
	pkg := derivePythonPackage(in, "wayfinder_client")

	listRef := resolvePyActionRef(pkg, sample.List, sample.ActionFiles, in.Options.SkipActions)
	detailRef := resolvePyActionRef(pkg, sample.Detail, sample.ActionFiles, in.Options.SkipActions)
	createRef := resolvePyActionRef(pkg, sample.Create, sample.ActionFiles, in.Options.SkipActions)
	updateRef := resolvePyActionRef(pkg, sample.Update, sample.ActionFiles, in.Options.SkipActions)
	deleteRef := resolvePyActionRef(pkg, sample.Delete, sample.ActionFiles, in.Options.SkipActions)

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
	rImps := newPyImportSet()
	rListURL := ""
	rListRoute := ""
	if listRef != nil {
		rListURL = rImps.add(listRef.modPath, listRef.funcName+"_url", "list_url")
		rListRoute = rImps.add(listRef.modPath, listRef.funcName+"_route", "list_route")
	}
	rDetailURL := ""
	rDetailRoute := ""
	if detailRef != nil {
		rDetailURL = rImps.add(detailRef.modPath, detailRef.funcName+"_url", "detail_url")
		rDetailRoute = rImps.add(detailRef.modPath, detailRef.funcName+"_route", "detail_route")
	}

	routesCode := fmt.Sprintf(`# 02 - Route & URL Helpers (runs offline in Pyodide playground)
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    build_route_url,
    join_url,
)
%s
# List endpoint: %s %s
list_route = %s
print("List route:", list_route)
print("List URL:", %s)
print("Resolved URL:", join_url("http://localhost:3000", list_route.url))

# Detail endpoint: %s %s
detail_route = %s
print("Detail route:", detail_route)
print("Detail URL:", %s)
`, pkg, rImps.render(),
		sample.List.Method, sample.List.TemplateURL,
		pyRouteExpr(rListRoute, sample.List, `RouteQueryOptions(query={"page": 2, "limit": 20})`),
		pyURLExpr(rListURL, sample.List, `RouteQueryOptions(query={"page": 2, "limit": 20})`),
		sample.Detail.Method, sample.Detail.TemplateURL,
		pyRouteExpr(rDetailRoute, sample.Detail, ""),
		pyURLExpr(rDetailURL, sample.Detail, ""))

	// 03_http_requests.py
	hImps := newPyImportSet()
	hListRoute := addPyRouteImport(hImps, listRef, "list_route")
	hDetailRoute := addPyRouteImport(hImps, detailRef, "detail_route")
	hCreateRoute := addPyRouteImport(hImps, createRef, "create_route")
	hUpdateRoute := addPyRouteImport(hImps, updateRef, "update_route")
	hDeleteRoute := addPyRouteImport(hImps, deleteRef, "delete_route")

	httpCode := fmt.Sprintf(`# 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    WayfinderClient,
    build_route_url,
)
%s
BASE_URL = os.environ.get("WAYFINDER_BASE_URL", "http://localhost:3000")

with WayfinderClient(base_url=BASE_URL) as client:
    # 1. GET list: %s %s
    items = client.request(%s)
    print("List:", items)

    # 2. GET detail: %s %s
    item = client.request(%s)
    print("Detail:", item)

    # 3. %s create: %s
    created = client.request(
        %s,
        body={"title": "Hello Wayfinder"},
    )
    print("Created:", created)

    # 4. %s update: %s
    updated = client.request(
        %s,
        body={"title": "Updated Title"},
    )
    print("Updated:", updated)

    # 5. %s delete: %s
    client.request(%s)
    print("Deleted successfully")
`, pkg, hImps.render(),
		sample.List.Method, sample.List.TemplateURL, pyRouteExpr(hListRoute, sample.List, `RouteQueryOptions(query={"page": 1})`),
		sample.Detail.Method, sample.Detail.TemplateURL, pyRouteExpr(hDetailRoute, sample.Detail, ""),
		sample.Create.Method, sample.Create.TemplateURL, pyRouteExpr(hCreateRoute, sample.Create, ""),
		sample.Update.Method, sample.Update.TemplateURL, pyRouteExpr(hUpdateRoute, sample.Update, ""),
		sample.Delete.Method, sample.Delete.TemplateURL, pyRouteExpr(hDeleteRoute, sample.Delete, ""))

	// 04_error_handling.py
	eImps := newPyImportSet()
	eCreateRoute := addPyRouteImport(eImps, createRef, "create_route")

	errCode := fmt.Sprintf(`# 04 - Error Handling: catching WayfinderHttpError & 422 validation errors
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, WayfinderHttpError, build_route_url
%s
client = WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", ""))

try:
    client.request(%s, body={})
except WayfinderHttpError as exc:
    print(f"HTTP {exc.status_code}: {exc.message}")
    if exc.status_code == 422 and exc.validation_errors:
        print("Validation errors:", exc.validation_errors)
`, pkg, eImps.render(), pyRouteExpr(eCreateRoute, sample.Create, ""))

	// 05_session_and_models.py
	modelHint := sample.SampleModel
	if modelHint == "" {
		modelHint = "Post"
	}
	extraCode := fmt.Sprintf(`# 05 - Custom requests.Session & Pydantic v2 Model Decoding
import requests
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, build_route_url

session = requests.Session()
session.headers.update({"X-App-Client": "wayfinder-python"})

with WayfinderClient(base_url="http://localhost:3000", session=session, timeout=10.0) as client:
    # Generated Pydantic v2 models live under %s.types (e.g. %s).
    # Pass response_type=%s to decode JSON responses into typed models:
    # result = client.request(%s, response_type=%s)
    print("Configured custom requests.Session with headers:", dict(session.headers))
`, pkg, pkg, modelHint, modelHint, pyRouteExpr("", sample.Detail, ""), modelHint)

	return []Example{
		makeExample("quickstart", "01_quickstart.py", "Quickstart & Client Setup", "Initialize `WayfinderClient` with base URL, default headers, and request timeout.", "python", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.py", "Route & URL Helpers", "Build `RouteDefinition` objects and URLs using generated action helpers (runs offline in Pyodide).", "python", routesCode, true),
		makeExample("http-requests", "03_http_requests.py", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` requests using generated route helpers.", "python", httpCode, false),
		makeExample("error-handling", "04_error_handling.py", "Error Handling & 422 Validation", "Catch `WayfinderHttpError` to inspect HTTP status codes and Goravel 422 validation errors.", "python", errCode, false),
		makeExample("session-models", "05_session_and_models.py", "Custom requests.Session & Pydantic v2 Models", "Reuse a configured `requests.Session` and decode responses into generated Pydantic v2 models.", "python", extraCode, true),
	}
}

func buildPythonAiohttpExamples(in Input, sample SampleContext) []Example {
	pkg := derivePythonPackage(in, "wayfinder_aiohttp_client")

	listRef := resolvePyActionRef(pkg, sample.List, sample.ActionFiles, in.Options.SkipActions)
	detailRef := resolvePyActionRef(pkg, sample.Detail, sample.ActionFiles, in.Options.SkipActions)
	createRef := resolvePyActionRef(pkg, sample.Create, sample.ActionFiles, in.Options.SkipActions)
	updateRef := resolvePyActionRef(pkg, sample.Update, sample.ActionFiles, in.Options.SkipActions)
	deleteRef := resolvePyActionRef(pkg, sample.Delete, sample.ActionFiles, in.Options.SkipActions)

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
	rImps := newPyImportSet()
	rListURL := ""
	rListRoute := ""
	if listRef != nil {
		rListURL = rImps.add(listRef.modPath, listRef.funcName+"_url", "list_url")
		rListRoute = rImps.add(listRef.modPath, listRef.funcName+"_route", "list_route")
	}
	rDetailURL := ""
	rDetailRoute := ""
	if detailRef != nil {
		rDetailURL = rImps.add(detailRef.modPath, detailRef.funcName+"_url", "detail_url")
		rDetailRoute = rImps.add(detailRef.modPath, detailRef.funcName+"_route", "detail_route")
	}

	routesCode := fmt.Sprintf(`# 02 - Route & URL Helpers (runs offline in Pyodide playground)
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    build_route_url,
    join_url,
)
%s
async def main() -> None:
    # List endpoint: %s %s
    list_route = %s
    print("List route:", list_route)
    print("List URL:", %s)
    print("Resolved URL:", join_url("http://localhost:3000", list_route.url))

    # Detail endpoint: %s %s
    detail_route = %s
    print("Detail route:", detail_route)
    print("Detail URL:", %s)

await main()
`, pkg, rImps.render(),
		sample.List.Method, sample.List.TemplateURL,
		pyRouteExpr(rListRoute, sample.List, `RouteQueryOptions(query={"page": 2, "limit": 20})`),
		pyURLExpr(rListURL, sample.List, `RouteQueryOptions(query={"page": 2, "limit": 20})`),
		sample.Detail.Method, sample.Detail.TemplateURL,
		pyRouteExpr(rDetailRoute, sample.Detail, ""),
		pyURLExpr(rDetailURL, sample.Detail, ""))

	// 03_http_requests.py
	hImps := newPyImportSet()
	hListRoute := addPyRouteImport(hImps, listRef, "list_route")
	hDetailRoute := addPyRouteImport(hImps, detailRef, "detail_route")
	hCreateRoute := addPyRouteImport(hImps, createRef, "create_route")
	hUpdateRoute := addPyRouteImport(hImps, updateRef, "update_route")
	hDeleteRoute := addPyRouteImport(hImps, deleteRef, "delete_route")

	httpCode := fmt.Sprintf(`# 03 - Reading & Mutating Data (async GET, POST, PUT/PATCH, DELETE)
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import (
    HttpMethod,
    RouteDefinition,
    RouteQueryOptions,
    WayfinderClient,
    build_route_url,
)
%s
BASE_URL = os.environ.get("WAYFINDER_BASE_URL", "http://localhost:3000")

async def main() -> None:
    async with WayfinderClient(base_url=BASE_URL) as client:
        # 1. GET list: %s %s
        items = await client.request(%s)
        print("List:", items)

        # 2. GET detail: %s %s
        item = await client.request(%s)
        print("Detail:", item)

        # 3. %s create: %s
        created = await client.request(
            %s,
            body={"title": "Hello Wayfinder"},
        )
        print("Created:", created)

        # 4. %s update: %s
        updated = await client.request(
            %s,
            body={"title": "Updated Title"},
        )
        print("Updated:", updated)

        # 5. %s delete: %s
        await client.request(%s)
        print("Deleted successfully")

await main()
`, pkg, hImps.render(),
		sample.List.Method, sample.List.TemplateURL, pyRouteExpr(hListRoute, sample.List, `RouteQueryOptions(query={"page": 1})`),
		sample.Detail.Method, sample.Detail.TemplateURL, pyRouteExpr(hDetailRoute, sample.Detail, ""),
		sample.Create.Method, sample.Create.TemplateURL, pyRouteExpr(hCreateRoute, sample.Create, ""),
		sample.Update.Method, sample.Update.TemplateURL, pyRouteExpr(hUpdateRoute, sample.Update, ""),
		sample.Delete.Method, sample.Delete.TemplateURL, pyRouteExpr(hDeleteRoute, sample.Delete, ""))

	// 04_error_handling.py
	eImps := newPyImportSet()
	eCreateRoute := addPyRouteImport(eImps, createRef, "create_route")

	errCode := fmt.Sprintf(`# 04 - Error Handling: catching WayfinderHttpError & 422 validation errors
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, WayfinderHttpError, build_route_url
%s
async def main() -> None:
    async with WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", "")) as client:
        try:
            await client.request(%s, body={})
        except WayfinderHttpError as exc:
            print(f"HTTP {exc.status_code}: {exc.message}")
            if exc.status_code == 422 and exc.validation_errors:
                print("Validation errors:", exc.validation_errors)

await main()
`, pkg, eImps.render(), pyRouteExpr(eCreateRoute, sample.Create, ""))

	// 05_concurrent_requests.py
	xImps := newPyImportSet()
	xListRoute := addPyRouteImport(xImps, listRef, "list_route")
	xDetailRoute := addPyRouteImport(xImps, detailRef, "detail_route")

	extraCode := fmt.Sprintf(`# 05 - Concurrent Requests with asyncio.gather
# Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
import asyncio
import os
from %s.wayfinder import HttpMethod, RouteDefinition, WayfinderClient, build_route_url
%s
async def main() -> None:
    async with WayfinderClient(base_url=os.environ.get("WAYFINDER_BASE_URL", ""), timeout=10.0) as client:
        list_task = client.request(%s)
        detail_task = client.request(%s)
        list_res, detail_res = await asyncio.gather(list_task, detail_task)
        print("Concurrent list:", list_res)
        print("Concurrent detail:", detail_res)

await main()
`, pkg, xImps.render(), pyRouteExpr(xListRoute, sample.List, ""), pyRouteExpr(xDetailRoute, sample.Detail, ""))

	return []Example{
		makeExample("quickstart", "01_quickstart.py", "Quickstart & Async Client Setup", "Open an async `WayfinderClient` (`async with`) with base URL, default headers, and timeout.", "python", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.py", "Route & URL Helpers", "Build `RouteDefinition` objects and URLs using generated action helpers (runs offline in Pyodide).", "python", routesCode, true),
		makeExample("http-requests", "03_http_requests.py", "Reading & Mutating Data (Async GET / POST / PUT / DELETE)", "Await typed `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` calls using generated route helpers.", "python", httpCode, false),
		makeExample("error-handling", "04_error_handling.py", "Error Handling & 422 Validation", "Catch `WayfinderHttpError` in async flows and inspect 422 validation errors.", "python", errCode, false),
		makeExample("concurrent-requests", "05_concurrent_requests.py", "Concurrent Requests with asyncio.gather", "Fan out multiple independent API calls concurrently over a shared `aiohttp.ClientSession`.", "python", extraCode, false),
	}
}

func addPyRouteImport(imps *pyImportSet, ref *pyActionRef, fallbackAlias string) string {
	if ref == nil {
		return ""
	}
	return imps.add(ref.modPath, ref.funcName+"_route", fallbackAlias)
}

func derivePythonPackage(in Input, fallback string) string {
	return pythonshared.DerivePackageName(in.Options, fallback)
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
