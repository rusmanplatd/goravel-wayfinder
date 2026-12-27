package javashared

import (
	"fmt"
	"path/filepath"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// WriteSharedRuntime writes RouteDefinition.java, HttpMethod.java, RouteQueryOptions.java,
// WayfinderUrlBuilder.java, and WayfinderHttpException.java into wayfinderDir.
func WriteSharedRuntime(wayfinderDir, basePkg string) ([]string, error) {
	files := map[string]string{
		"HttpMethod.java":             renderHttpMethodJava(basePkg),
		"RouteDefinition.java":        renderRouteDefinitionJava(basePkg),
		"RouteQueryOptions.java":      renderRouteQueryOptionsJava(basePkg),
		"WayfinderUrlBuilder.java":    renderWayfinderUrlBuilderJava(basePkg),
		"WayfinderHttpException.java": renderWayfinderHttpExceptionJava(basePkg),
	}

	var out []string
	for name, content := range files {
		p := filepath.Join(wayfinderDir, name)
		if err := target.WriteFileWithDirs(p, content); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func renderHttpMethodJava(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

public enum HttpMethod {
    GET,
    POST,
    PUT,
    PATCH,
    DELETE,
    HEAD,
    OPTIONS
}
`, GeneratedFileHeader, basePkg)
}

func renderRouteDefinitionJava(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

public record RouteDefinition(String url, HttpMethod method) {}
`, GeneratedFileHeader, basePkg)
}

func renderRouteQueryOptionsJava(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Map;

public final class RouteQueryOptions {
    private final Map<String, Object> query;
    private final Map<String, Object> mergeQuery;

    public RouteQueryOptions(Map<String, Object> query, Map<String, Object> mergeQuery) {
        this.query = query == null ? Collections.emptyMap() : new LinkedHashMap<>(query);
        this.mergeQuery = mergeQuery == null ? Collections.emptyMap() : new LinkedHashMap<>(mergeQuery);
    }

    public static RouteQueryOptions of(Map<String, Object> query) {
        return new RouteQueryOptions(query, Collections.emptyMap());
    }

    public Map<String, Object> getQuery() {
        return Collections.unmodifiableMap(query);
    }

    public Map<String, Object> getMergeQuery() {
        return Collections.unmodifiableMap(mergeQuery);
    }
}
`, GeneratedFileHeader, basePkg)
}

func renderWayfinderUrlBuilderJava(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

public final class WayfinderUrlBuilder {
    private static final Map<String, Object> URL_DEFAULTS = new ConcurrentHashMap<>();

    private WayfinderUrlBuilder() {}

    public static void setUrlDefaults(Map<String, Object> defaults) {
        URL_DEFAULTS.clear();
        if (defaults != null) {
            URL_DEFAULTS.putAll(defaults);
        }
    }

    public static void addUrlDefault(String key, Object value) {
        if (key != null && value != null) {
            URL_DEFAULTS.put(key, value);
        }
    }

    public static String buildQueryString(RouteQueryOptions options) {
        if (options == null) {
            return "";
        }
        Map<String, Object> merged = new LinkedHashMap<>();
        merged.putAll(options.getQuery());
        merged.putAll(options.getMergeQuery());
        if (merged.isEmpty()) {
            return "";
        }
        StringBuilder sb = new StringBuilder();
        for (Map.Entry<String, Object> entry : merged.entrySet()) {
            if (entry.getValue() == null) {
                continue;
            }
            if (!sb.isEmpty()) {
                sb.append('&');
            }
            sb.append(URLEncoder.encode(entry.getKey(), StandardCharsets.UTF_8));
            sb.append('=');
            sb.append(URLEncoder.encode(String.valueOf(entry.getValue()), StandardCharsets.UTF_8));
        }
        return sb.isEmpty() ? "" : "?" + sb;
    }

    public static String buildRouteUrl(String template, Map<String, Object> params, RouteQueryOptions options) {
        String result = template;
        if (params != null) {
            for (Map.Entry<String, Object> entry : params.entrySet()) {
                String name = entry.getKey();
                Object val = entry.getValue() != null ? entry.getValue() : URL_DEFAULTS.get(name);
                String reqTok = "{" + name + "}";
                String optTok = "{" + name + "?}";
                if (val == null) {
                    result = result.replace("/" + optTok, "").replace(optTok, "");
                } else {
                    String encoded = URLEncoder.encode(String.valueOf(val), StandardCharsets.UTF_8).replace("+", "%%20");
                    result = result.replace(reqTok, encoded).replace(optTok, encoded);
                }
            }
        }
        result = result.replaceAll("/?\\{[^}]+\\?\\}", "");
        if (result.isEmpty()) {
            result = "/";
        }
        return result + buildQueryString(options);
    }
}
`, GeneratedFileHeader, basePkg)
}

func renderWayfinderHttpExceptionJava(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

public class WayfinderHttpException extends RuntimeException {
    private static final ObjectMapper LENIENT_MAPPER = new ObjectMapper();

    private final int statusCode;
    private final String responseBody;
    private final Map<String, List<String>> validationErrors;

    public WayfinderHttpException(
        int statusCode,
        String message,
        String responseBody,
        Map<String, List<String>> validationErrors,
        Throwable cause
    ) {
        super(message, cause);
        this.statusCode = statusCode;
        this.responseBody = responseBody;
        this.validationErrors = validationErrors == null
            ? Collections.emptyMap()
            : Collections.unmodifiableMap(validationErrors);
    }

    public int getStatusCode() {
        return statusCode;
    }

    public String getResponseBody() {
        return responseBody;
    }

    public Map<String, List<String>> getValidationErrors() {
        return validationErrors;
    }

    public static Map<String, List<String>> parseValidationErrors(String rawBody) {
        if (rawBody == null || rawBody.isBlank()) {
            return Collections.emptyMap();
        }
        try {
            JsonNode root = LENIENT_MAPPER.readTree(rawBody);
            JsonNode errors = root.get("errors");
            if (errors == null || !errors.isObject()) {
                return Collections.emptyMap();
            }
            Map<String, List<String>> result = new LinkedHashMap<>();
            Iterator<Map.Entry<String, JsonNode>> fields = errors.fields();
            while (fields.hasNext()) {
                Map.Entry<String, JsonNode> entry = fields.next();
                List<String> msgs = new ArrayList<>();
                JsonNode val = entry.getValue();
                if (val.isArray()) {
                    for (JsonNode item : val) {
                        if (item.isTextual()) {
                            msgs.add(item.asText());
                        }
                    }
                } else if (val.isObject()) {
                    Iterator<JsonNode> ruleVals = val.elements();
                    while (ruleVals.hasNext()) {
                        JsonNode item = ruleVals.next();
                        if (item.isTextual()) {
                            msgs.add(item.asText());
                        }
                    }
                } else if (val.isTextual()) {
                    msgs.add(val.asText());
                }
                if (!msgs.isEmpty()) {
                    result.put(entry.getKey(), Collections.unmodifiableList(msgs));
                }
            }
            return result;
        } catch (Exception ignored) {
            return Collections.emptyMap();
        }
    }

    public static String extractMessage(String rawBody, String fallback) {
        if (rawBody != null && !rawBody.isBlank()) {
            try {
                JsonNode root = LENIENT_MAPPER.readTree(rawBody);
                JsonNode msg = root.get("message");
                if (msg != null && msg.isTextual() && !msg.asText().isBlank()) {
                    return msg.asText();
                }
            } catch (Exception ignored) {
            }
        }
        return fallback;
    }
}
`, GeneratedFileHeader, basePkg)
}
