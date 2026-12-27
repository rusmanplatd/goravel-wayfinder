package swift

import "github.com/rusmanplatd/goravel-wayfinder/internal/targets/swiftshared"

const wayfinderClientSwift = swiftshared.GeneratedFileHeader + `import Foundation

public struct EmptyResponse: Codable, Sendable, Equatable {
    public init() {}
}

public final class WayfinderClient: @unchecked Sendable {
    public let baseURL: String
    public let session: URLSession
    public let defaultHeaders: [String: String]
    public let decoder: JSONDecoder
    public let encoder: JSONEncoder

    public init(
        baseURL: String = "",
        session: URLSession = .shared,
        defaultHeaders: [String: String] = [:],
        decoder: JSONDecoder? = nil,
        encoder: JSONEncoder? = nil
    ) {
        self.baseURL = baseURL.hasSuffix("/") ? String(baseURL.dropLast()) : baseURL
        self.session = session
        self.defaultHeaders = defaultHeaders
        self.decoder = decoder ?? WayfinderClient.makeDefaultDecoder()
        self.encoder = encoder ?? WayfinderClient.makeDefaultEncoder()
    }

    public static func makeDefaultDecoder() -> JSONDecoder {
        let dec = JSONDecoder()
        dec.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let str = try container.decode(String.self)
            let isoFrac = ISO8601DateFormatter()
            isoFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            if let date = isoFrac.date(from: str) {
                return date
            }
            let isoPlain = ISO8601DateFormatter()
            isoPlain.formatOptions = [.withInternetDateTime]
            if let date = isoPlain.date(from: str) {
                return date
            }
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Invalid ISO8601 date: \(str)")
        }
        return dec
    }

    public static func makeDefaultEncoder() -> JSONEncoder {
        let enc = JSONEncoder()
        enc.dateEncodingStrategy = .iso8601
        return enc
    }

    public func request<Response: Decodable>(
        _ route: RouteDefinition,
        headers: [String: String] = [:]
    ) async throws -> Response {
        let data = try await send(route, bodyData: nil, headers: headers)
        if Response.self == EmptyResponse.self && data.isEmpty {
            return EmptyResponse() as! Response
        }
        return try decoder.decode(Response.self, from: data)
    }

    public func request<Body: Encodable, Response: Decodable>(
        _ route: RouteDefinition,
        body: Body,
        headers: [String: String] = [:]
    ) async throws -> Response {
        let encoded = try encoder.encode(body)
        let data = try await send(route, bodyData: encoded, headers: headers)
        if Response.self == EmptyResponse.self && data.isEmpty {
            return EmptyResponse() as! Response
        }
        return try decoder.decode(Response.self, from: data)
    }

    private func send(
        _ route: RouteDefinition,
        bodyData: Data?,
        headers: [String: String]
    ) async throws -> Data {
        let fullURLString: String
        if route.url.hasPrefix("http://") || route.url.hasPrefix("https://") || route.url.hasPrefix("//") {
            fullURLString = route.url.hasPrefix("//") ? "https:" + route.url : route.url
        } else {
            let path = route.url.hasPrefix("/") ? route.url : "/" + route.url
            fullURLString = baseURL + path
        }

        guard let url = URL(string: fullURLString) else {
            throw WayfinderHTTPError(statusCode: 0, message: "Invalid URL: \(fullURLString)")
        }

        var req = URLRequest(url: url)
        req.httpMethod = route.method.rawValue
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if let bodyData {
            req.httpBody = bodyData
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        for (k, v) in defaultHeaders {
            req.setValue(v, forHTTPHeaderField: k)
        }
        for (k, v) in headers {
            req.setValue(v, forHTTPHeaderField: k)
        }

        let (data, response) = try await session.data(for: req)
        guard let httpResp = response as? HTTPURLResponse else {
            return data
        }

        guard (200..<300).contains(httpResp.statusCode) else {
            let validationErrors = httpResp.statusCode == 422
                ? WayfinderHTTPError.parseValidationErrors(from: data)
                : nil
            var message = HTTPURLResponse.localizedString(forStatusCode: httpResp.statusCode)
            if let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let msg = json["message"] as? String, !msg.isEmpty {
                message = msg
            }
            throw WayfinderHTTPError(
                statusCode: httpResp.statusCode,
                message: message,
                data: data,
                validationErrors: validationErrors
            )
        }

        return data
    }
}

public final class WayfinderHTTP: @unchecked Sendable {
    private static let lock = NSLock()
    private static var _defaultClient = WayfinderClient()

    public static var ` + "`default`" + `: WayfinderClient {
        lock.lock()
        defer { lock.unlock() }
        return _defaultClient
    }

    public static func configure(_ client: WayfinderClient) {
        lock.lock()
        defer { lock.unlock() }
        _defaultClient = client
    }

    public static func configure(
        baseURL: String,
        session: URLSession = .shared,
        defaultHeaders: [String: String] = [:]
    ) {
        configure(WayfinderClient(baseURL: baseURL, session: session, defaultHeaders: defaultHeaders))
    }
}
`
