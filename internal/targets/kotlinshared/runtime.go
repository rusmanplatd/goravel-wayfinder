package kotlinshared

import "fmt"

// RenderWayfinderRuntimeKt renders transport-agnostic Wayfinder.kt (HttpMethod, RouteDefinition,
// RouteQueryOptions, WayfinderUrlDefaults, URL/query builders, and WayfinderHttpException 422 parser).
func RenderWayfinderRuntimeKt(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.net.URLEncoder
import java.nio.charset.StandardCharsets

enum class HttpMethod(val value: String) {
    GET("GET"),
    POST("POST"),
    PUT("PUT"),
    PATCH("PATCH"),
    DELETE("DELETE"),
    HEAD("HEAD"),
    OPTIONS("OPTIONS"),
}

data class RouteDefinition(
    val url: String,
    val method: HttpMethod,
)

data class RouteQueryOptions(
    val query: Map<String, Any?> = emptyMap(),
    val mergeQuery: Map<String, Any?> = emptyMap(),
)

object WayfinderUrlDefaults {
    private val defaults = mutableMapOf<String, Any>()

    fun set(values: Map<String, Any>) {
        defaults.clear()
        defaults.putAll(values)
    }

    fun add(key: String, value: Any) {
        defaults[key] = value
    }

    fun get(key: String): Any? = defaults[key]

    fun clear() {
        defaults.clear()
    }
}

fun buildQueryMap(options: RouteQueryOptions?): Map<String, String> {
    if (options == null) return emptyMap()
    val merged = linkedMapOf<String, Any?>()
    merged.putAll(options.query)
    merged.putAll(options.mergeQuery)
    val out = linkedMapOf<String, String>()
    for ((k, v) in merged) {
        if (v != null) {
            out[k] = v.toString()
        }
    }
    return out
}

fun buildQueryString(options: RouteQueryOptions?): String {
    val map = buildQueryMap(options)
    if (map.isEmpty()) return ""
    val pairs = map.entries.joinToString("&") { (k, v) ->
        "${URLEncoder.encode(k, StandardCharsets.UTF_8)}=${URLEncoder.encode(v, StandardCharsets.UTF_8)}"
    }
    return "?$pairs"
}

fun buildRouteUrl(
    template: String,
    params: Map<String, Any?> = emptyMap(),
    options: RouteQueryOptions? = null,
): String {
    var result = template
    for ((name, rawVal) in params) {
        val value = rawVal ?: WayfinderUrlDefaults.get(name)
        val requiredToken = "{$name}"
        val optionalToken = "{$name?}"
        if (value == null) {
            result = result.replace("/$optionalToken", "").replace(optionalToken, "")
        } else {
            val encoded = URLEncoder.encode(value.toString(), StandardCharsets.UTF_8).replace("+", "%%20")
            result = result.replace(requiredToken, encoded).replace(optionalToken, encoded)
        }
    }
    result = result.replace(Regex("/\\{[^}]+\\?\\}"), "").replace(Regex("\\{[^}]+\\?\\}"), "")
    if (result.isEmpty()) {
        result = "/"
    }
    return result + buildQueryString(options)
}

class WayfinderHttpException(
    val statusCode: Int,
    override val message: String,
    val responseBody: String? = null,
    val validationErrors: Map<String, List<String>>? = null,
    cause: Throwable? = null,
) : RuntimeException(message, cause) {

    companion object {
        private val lenientJson = Json { ignoreUnknownKeys = true }

        fun fromStatus(
            statusCode: Int,
            rawBody: String?,
            fallbackMessage: String? = null,
            cause: Throwable? = null,
        ): WayfinderHttpException {
            val validationErrors = if (statusCode == 422 && !rawBody.isNullOrBlank()) {
                parseValidationErrors(rawBody)
            } else {
                null
            }
            val msg = extractMessage(rawBody) ?: fallbackMessage ?: "HTTP $statusCode"
            return WayfinderHttpException(
                statusCode = statusCode,
                message = msg,
                responseBody = rawBody,
                validationErrors = validationErrors,
                cause = cause,
            )
        }

        fun parseValidationErrors(rawBody: String): Map<String, List<String>>? {
            val root = runCatching { lenientJson.parseToJsonElement(rawBody) as? JsonObject }.getOrNull()
                ?: return null
            val errorsObj = root["errors"] as? JsonObject ?: return null
            val result = linkedMapOf<String, List<String>>()
            for ((field, elem) in errorsObj) {
                val messages = extractErrorMessages(elem)
                if (messages.isNotEmpty()) {
                    result[field] = messages
                }
            }
            return result.ifEmpty { null }
        }

        private fun extractErrorMessages(elem: JsonElement): List<String> = when (elem) {
            is JsonArray -> elem.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
            is JsonObject -> elem.values.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
            is JsonPrimitive -> listOfNotNull(elem.contentOrNull)
        }

        fun extractMessage(rawBody: String?): String? {
            if (rawBody.isNullOrBlank()) return null
            val root = runCatching { lenientJson.parseToJsonElement(rawBody) as? JsonObject }.getOrNull()
                ?: return null
            return (root["message"] as? JsonPrimitive)?.contentOrNull
        }
    }
}
`, GeneratedFileHeader, basePkg)
}
