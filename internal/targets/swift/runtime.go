package swift

const wayfinderRuntimeSwift = generatedFileHeader + `import Foundation

public enum HTTPMethod: String, Sendable, Codable, Equatable {
    case get = "GET"
    case post = "POST"
    case put = "PUT"
    case patch = "PATCH"
    case delete = "DELETE"
    case head = "HEAD"
    case options = "OPTIONS"
}

public struct RouteDefinition: Sendable, Equatable {
    public let url: String
    public let method: HTTPMethod

    public init(url: String, method: HTTPMethod) {
        self.url = url
        self.method = method
    }
}

public enum QueryValue: Sendable, Equatable {
    case string(String)
    case int(Int)
    case double(Double)
    case bool(Bool)

    public var stringValue: String {
        switch self {
        case .string(let v): return v
        case .int(let v): return String(v)
        case .double(let v): return String(v)
        case .bool(let v): return v ? "true" : "false"
        }
    }
}

public struct RouteQueryOptions: Sendable, Equatable {
    public let query: [String: QueryValue]
    public let mergeQuery: [String: QueryValue]

    public init(
        query: [String: QueryValue] = [:],
        mergeQuery: [String: QueryValue] = [:]
    ) {
        self.query = query
        self.mergeQuery = mergeQuery
    }
}

public final class WayfinderURLDefaults: @unchecked Sendable {
    public static let shared = WayfinderURLDefaults()
    private let lock = NSLock()
    private var values: [String: String] = [:]

    private init() {}

    public func set(_ defaults: [String: String]) {
        lock.lock()
        defer { lock.unlock() }
        values = defaults
    }

    public func add(_ key: String, value: String) {
        lock.lock()
        defer { lock.unlock() }
        values[key] = value
    }

    public func get(_ key: String) -> String? {
        lock.lock()
        defer { lock.unlock() }
        return values[key]
    }
}

public func buildQueryString(_ options: RouteQueryOptions?) -> String {
    guard let options else { return "" }
    var merged = options.query
    for (k, v) in options.mergeQuery {
        merged[k] = v
    }
    guard !merged.isEmpty else { return "" }
    var components = URLComponents()
    components.queryItems = merged.keys.sorted().map { key in
        URLQueryItem(name: key, value: merged[key]?.stringValue)
    }
    guard let q = components.percentEncodedQuery, !q.isEmpty else { return "" }
    return "?" + q
}

public func buildRouteURL(
    template: String,
    params: [String: String?] = [:],
    options: RouteQueryOptions? = nil
) -> String {
    var result = template
    for (name, rawVal) in params {
        let value = rawVal ?? WayfinderURLDefaults.shared.get(name)
        let reqTok = "{\(name)}"
        let optTok = "{\(name)?}"
        if let value {
            let escaped = value.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? value
            result = result.replacingOccurrences(of: reqTok, with: escaped)
            result = result.replacingOccurrences(of: optTok, with: escaped)
        } else {
            result = result.replacingOccurrences(of: "/\(optTok)", with: "")
            result = result.replacingOccurrences(of: optTok, with: "")
        }
    }
    if let regex = try? NSRegularExpression(pattern: "/?\\{[^}]+\\?\\}") {
        let range = NSRange(result.startIndex..., in: result)
        result = regex.stringByReplacingMatches(in: result, range: range, withTemplate: "")
    }
    if result.isEmpty {
        result = "/"
    }
    return result + buildQueryString(options)
}

public enum AnyCodable: Codable, Sendable, Equatable {
    case null
    case bool(Bool)
    case int(Int)
    case double(Double)
    case string(String)
    case array([AnyCodable])
    case object([String: AnyCodable])

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let v = try? container.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? container.decode(Int.self) {
            self = .int(v)
        } else if let v = try? container.decode(Double.self) {
            self = .double(v)
        } else if let v = try? container.decode(String.self) {
            self = .string(v)
        } else if let v = try? container.decode([AnyCodable].self) {
            self = .array(v)
        } else if let v = try? container.decode([String: AnyCodable].self) {
            self = .object(v)
        } else {
            self = .null
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .null: try container.encodeNil()
        case .bool(let v): try container.encode(v)
        case .int(let v): try container.encode(v)
        case .double(let v): try container.encode(v)
        case .string(let v): try container.encode(v)
        case .array(let v): try container.encode(v)
        case .object(let v): try container.encode(v)
        }
    }
}

public struct WayfinderHTTPError: Error, Sendable, Equatable {
    public let statusCode: Int
    public let message: String
    public let data: Data?
    public let validationErrors: [String: [String]]?

    public init(
        statusCode: Int,
        message: String,
        data: Data? = nil,
        validationErrors: [String: [String]]? = nil
    ) {
        self.statusCode = statusCode
        self.message = message
        self.data = data
        self.validationErrors = validationErrors
    }

    public static func parseValidationErrors(from data: Data) -> [String: [String]]? {
        guard
            let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
            let errors = json["errors"] as? [String: Any]
        else {
            return nil
        }

        var result: [String: [String]] = [:]
        for (field, raw) in errors {
            if let arr = raw as? [String], !arr.isEmpty {
                result[field] = arr
            } else if let dict = raw as? [String: String] {
                let msgs = dict.keys.sorted().compactMap { dict[$0] }
                if !msgs.isEmpty {
                    result[field] = msgs
                }
            } else if let str = raw as? String {
                result[field] = [str]
            }
        }
        return result.isEmpty ? nil : result
    }
}
`

const wayfinderClientSwift = generatedFileHeader + `import Foundation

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
