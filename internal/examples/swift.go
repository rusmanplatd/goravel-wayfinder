package examples

import (
	"fmt"

	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/swiftshared"
)

func buildSwiftURLSessionExamples(in Input, sample SampleContext) []Example {
	pkgName := swiftshared.DerivePackageName(in.Options, in.OutputPath, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure WayfinderClient (URLSession)
import Foundation
import %s

let client = WayfinderClient(
    baseURL: "http://localhost:3000",
    defaultHeaders: [
        "Accept": "application/json",
        "Authorization": "Bearer <your-token>",
    ]
)

print("Wayfinder Swift (URLSession) client ready for:", client.baseURL)
`, pkgName)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
import Foundation
import %s

WayfinderURLDefaults.shared.set(["locale": "en"])

// List endpoint: %s %s
let listQuery = wayfinderQueryParams(RouteQueryOptions(query: ["page": 2, "limit": 20]))
print("List URL:", "%s" + listQuery)

// Detail endpoint: %s %s
let detailRoute = RouteDefinition(url: "%s", method: "GET")
print("Detail route:", detailRoute)

// Named route: %s
print("Named route URL:", "%s")
`, pkgName,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (async/await URLSession)
import Foundation
import %s

func runRequests() async throws {
    let client = WayfinderClient(baseURL: "http://localhost:3000")

    // 1. GET list:   %s %s
    // 2. GET detail: %s %s
    // 3. Create:     %s %s
    // 4. Update:     %s %s
    // 5. Delete:     %s %s
    let _: EmptyResponse = try await client.request(
        RouteDefinition(url: "%s", method: "%s")
    )
    print("Request completed against", client.baseURL)
}
`, pkgName,
		sample.List.Method, sample.List.TemplateURL,
		sample.Detail.Method, sample.Detail.TemplateURL,
		sample.Create.Method, sample.Create.TemplateURL,
		sample.Update.Method, sample.Update.TemplateURL,
		sample.Delete.Method, sample.Delete.TemplateURL,
		sample.Delete.SampleURL, sample.Delete.Method)

	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderError & 422 validation errors
import Foundation
import %s

func submitSafely() async {
    let client = WayfinderClient(baseURL: "http://localhost:3000")
    do {
        let _: EmptyResponse = try await client.request(
            RouteDefinition(url: "%s", method: "%s"),
            body: [String: String]()
        )
    } catch let error as WayfinderError {
        print("WayfinderError:", error)
    } catch {
        print("Unexpected error:", error)
    }
}
`, pkgName, sample.Create.SampleURL, sample.Create.Method)

	extraCode := fmt.Sprintf(`// 05 - Swift Concurrency (async let) & Custom URLSessionConfiguration
import Foundation
import %s

func fetchConcurrently() async throws {
    let config = URLSessionConfiguration.default
    config.timeoutIntervalForRequest = 15
    let session = URLSession(configuration: config)

    let client = WayfinderClient(baseURL: "http://localhost:3000", session: session)

    async let first = RouteDefinition(url: "%s", method: "GET")
    async let second = RouteDefinition(url: "%s", method: "GET")
    let (r1, r2) = await (first, second)
    print("Prepared concurrent Swift calls for", client.baseURL, r1.url, r2.url)
}
`, pkgName, sample.List.SampleURL, sample.Detail.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.swift", "Quickstart & URLSession Client Setup", "Initialize `WayfinderClient` with base URL and default headers.", "swift", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.swift", "Route & URL Helpers", "Build query strings and `RouteDefinition` structs with global URL defaults.", "swift", routesCode, false),
		makeExample("http-requests", "03_http_requests.swift", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `async throws` requests with `Codable` & `Sendable` models.", "swift", httpCode, false),
		makeExample("error-handling", "04_error_handling.swift", "Error Handling & 422 Validation", "Catch `WayfinderError` to handle HTTP status codes and validation errors.", "swift", errCode, false),
		makeExample("swift-concurrency", "05_swift_concurrency.swift", "Swift Concurrency & Custom URLSession", "Customize `URLSessionConfiguration` timeouts and run concurrent requests with `async let`.", "swift", extraCode, false),
	}
}

func buildSwiftAlamofireExamples(in Input, sample SampleContext) []Example {
	pkgName := swiftshared.DerivePackageName(in.Options, in.OutputPath, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure WayfinderClient (Alamofire)
import Alamofire
import Foundation
import %s

let client = WayfinderClient(
    baseURL: "http://localhost:3000",
    defaultHeaders: [
        "Accept": "application/json",
        "Authorization": "Bearer <your-token>",
    ]
)

print("Wayfinder Swift (Alamofire) client ready for:", client.baseURL)
`, pkgName)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
import Foundation
import %s

WayfinderURLDefaults.shared.set(["locale": "en"])

// List endpoint: %s %s
let listQuery = wayfinderQueryParams(RouteQueryOptions(query: ["page": 2, "limit": 20]))
print("List URL:", "%s" + listQuery)

// Detail endpoint: %s %s
let detailRoute = RouteDefinition(url: "%s", method: "GET")
print("Detail route:", detailRoute)

// Named route: %s
print("Named route URL:", "%s")
`, pkgName,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (Alamofire async/await)
import Foundation
import %s

func runRequests() async throws {
    let client = WayfinderClient(baseURL: "http://localhost:3000")

    // 1. GET list:   %s %s
    // 2. GET detail: %s %s
    // 3. Create:     %s %s
    // 4. Update:     %s %s
    // 5. Delete:     %s %s
    let _: EmptyResponse = try await client.request(
        RouteDefinition(url: "%s", method: "%s")
    )
    print("Alamofire request completed against", client.baseURL)
}
`, pkgName,
		sample.List.Method, sample.List.TemplateURL,
		sample.Detail.Method, sample.Detail.TemplateURL,
		sample.Create.Method, sample.Create.TemplateURL,
		sample.Update.Method, sample.Update.TemplateURL,
		sample.Delete.Method, sample.Delete.TemplateURL,
		sample.Delete.SampleURL, sample.Delete.Method)

	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderError & 422 validation errors
import Foundation
import %s

func submitSafely() async {
    let client = WayfinderClient(baseURL: "http://localhost:3000")
    do {
        let _: EmptyResponse = try await client.request(
            RouteDefinition(url: "%s", method: "%s"),
            body: [String: String]()
        )
    } catch let error as WayfinderError {
        print("WayfinderError:", error)
    } catch {
        print("Unexpected error:", error)
    }
}
`, pkgName, sample.Create.SampleURL, sample.Create.Method)

	extraCode := fmt.Sprintf(`// 05 - Alamofire RequestInterceptor (Auth Refresh & Retry)
import Alamofire
import Foundation
import %s

final class AuthInterceptor: RequestInterceptor, @unchecked Sendable {
    let token: String
    init(token: String) { self.token = token }

    func adapt(_ urlRequest: URLRequest, for session: Session, completion: @escaping (Result<URLRequest, Error>) -> Void) {
        var req = urlRequest
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        completion(.success(req))
    }
}

let client = WayfinderClient(
    baseURL: "http://localhost:3000",
    interceptor: AuthInterceptor(token: "<dynamic-token>")
)
print("Alamofire client configured with RequestInterceptor for %s:", client.baseURL)
`, pkgName, sample.List.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.swift", "Quickstart & Alamofire Client Setup", "Initialize `WayfinderClient` with base URL and `HTTPHeaders`.", "swift", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.swift", "Route & URL Helpers", "Build query strings and `RouteDefinition` structs with global URL defaults.", "swift", routesCode, false),
		makeExample("http-requests", "03_http_requests.swift", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `async throws` Alamofire requests with `Codable` models.", "swift", httpCode, false),
		makeExample("error-handling", "04_error_handling.swift", "Error Handling & 422 Validation", "Catch `WayfinderError` for HTTP status codes and 422 validation errors.", "swift", errCode, false),
		makeExample("alamofire-interceptor", "05_alamofire_interceptor.swift", "Alamofire RequestInterceptor", "Attach a `RequestInterceptor` for dynamic token injection and retry policies.", "swift", extraCode, false),
	}
}
