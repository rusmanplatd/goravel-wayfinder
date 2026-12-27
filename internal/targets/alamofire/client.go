package alamofire

import "github.com/rusmanplatd/goravel-wayfinder/internal/targets/swiftshared"

const alamofireClientSwift = swiftshared.GeneratedFileHeader + `import Alamofire
import Foundation

public struct EmptyResponse: Codable, Sendable, Equatable {
    public init() {}
}

public final class WayfinderClient: @unchecked Sendable {
    public let baseURL: String
    public let session: Session
    public let defaultHeaders: HTTPHeaders
    public let interceptor: (any RequestInterceptor)?
    public let decoder: JSONDecoder
    public let encoder: JSONEncoder

    public init(
        baseURL: String = "",
        session: Session = .default,
        defaultHeaders: HTTPHeaders = [:],
        interceptor: (any RequestInterceptor)? = nil,
        decoder: JSONDecoder? = nil,
        encoder: JSONEncoder? = nil
    ) {
        self.baseURL = baseURL.hasSuffix("/") ? String(baseURL.dropLast()) : baseURL
        self.session = session
        self.defaultHeaders = defaultHeaders
        self.interceptor = interceptor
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

    public func request<Response: Decodable & Sendable>(
        _ route: RouteDefinition,
        headers: [String: String] = [:]
    ) async throws -> Response {
        let data = try await send(route, headers: headers)
        if Response.self == EmptyResponse.self && data.isEmpty {
            return EmptyResponse() as! Response
        }
        return try decoder.decode(Response.self, from: data)
    }

    public func request<Body: Encodable & Sendable, Response: Decodable & Sendable>(
        _ route: RouteDefinition,
        body: Body,
        headers: [String: String] = [:]
    ) async throws -> Response {
        let data = try await send(route, body: body, headers: headers)
        if Response.self == EmptyResponse.self && data.isEmpty {
            return EmptyResponse() as! Response
        }
        return try decoder.decode(Response.self, from: data)
    }

    private func resolveURL(_ path: String) -> String {
        if path.hasPrefix("http://") || path.hasPrefix("https://") {
            return path
        }
        if path.hasPrefix("//") {
            return "https:" + path
        }
        let normalized = path.hasPrefix("/") ? path : "/" + path
        return baseURL + normalized
    }

    private func mergedHeaders(_ extra: [String: String]) -> HTTPHeaders {
        var all = defaultHeaders
        all.update(name: "Accept", value: "application/json")
        for (k, v) in extra {
            all.update(name: k, value: v)
        }
        return all
    }

    private func send(
        _ route: RouteDefinition,
        headers: [String: String]
    ) async throws -> Data {
        let afMethod = Alamofire.HTTPMethod(rawValue: route.method.rawValue)
        let response = await session.request(
            resolveURL(route.url),
            method: afMethod,
            headers: mergedHeaders(headers),
            interceptor: interceptor
        ).serializingData().response
        return try handleResponse(response)
    }

    private func send<Body: Encodable & Sendable>(
        _ route: RouteDefinition,
        body: Body,
        headers: [String: String]
    ) async throws -> Data {
        let afMethod = Alamofire.HTTPMethod(rawValue: route.method.rawValue)
        let response = await session.request(
            resolveURL(route.url),
            method: afMethod,
            parameters: body,
            encoder: JSONParameterEncoder(encoder: encoder),
            headers: mergedHeaders(headers),
            interceptor: interceptor
        ).serializingData().response
        return try handleResponse(response)
    }

    private func handleResponse(_ response: DataResponse<Data, AFError>) throws -> Data {
        let data = response.data ?? Data()
        if let httpResp = response.response {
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
        if let err = response.error {
            throw WayfinderHTTPError(statusCode: 0, message: err.localizedDescription, data: data)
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
        session: Session = .default,
        defaultHeaders: HTTPHeaders = [:],
        interceptor: (any RequestInterceptor)? = nil
    ) {
        configure(WayfinderClient(
            baseURL: baseURL,
            session: session,
            defaultHeaders: defaultHeaders,
            interceptor: interceptor
        ))
    }
}
`
