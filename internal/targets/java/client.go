package java

import (
	"fmt"
	"path/filepath"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/javashared"
)

func renderApacheBuildGradle(opts target.TargetOptions, javaPkg string) string {
	httpClientVer := opts.OptionString("httpclient5_version", "5.4.1")
	jacksonVer := opts.OptionString("jackson_version", "2.18.2")
	javaVer := opts.OptionString("java_version", "17")
	version := opts.PackageVersion
	if version == "" {
		version = "0.1.0"
	}

	return fmt.Sprintf(`plugins {
    `+"`java-library`"+`
    `+"`maven-publish`"+`
}

group = %q
version = %q

java {
    toolchain {
        languageVersion = JavaLanguageVersion.of(%s)
    }
}

repositories {
    mavenCentral()
}

dependencies {
    api("org.apache.httpcomponents.client5:httpclient5:%s")
    api("com.fasterxml.jackson.core:jackson-databind:%s")
    api("com.fasterxml.jackson.datatype:jackson-datatype-jsr310:%s")
}
`, javaPkg, version, javaVer, httpClientVer, jacksonVer, jacksonVer) +
		target.RenderGradlePublishExtras(opts, "wayfinder-java-client", "Auto-generated Goravel Wayfinder Java/Apache HttpClient client.")
}

func writeApacheClientFiles(wayfinderDir, basePkg string) ([]string, error) {
	files := map[string]string{
		"WayfinderClient.java": renderApacheWayfinderClient(basePkg),
		"WayfinderHttp.java":   renderApacheWayfinderHttp(basePkg),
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

func renderApacheWayfinderClient(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import org.apache.hc.client5.http.classic.methods.HttpDelete;
import org.apache.hc.client5.http.classic.methods.HttpGet;
import org.apache.hc.client5.http.classic.methods.HttpHead;
import org.apache.hc.client5.http.classic.methods.HttpOptions;
import org.apache.hc.client5.http.classic.methods.HttpPatch;
import org.apache.hc.client5.http.classic.methods.HttpPost;
import org.apache.hc.client5.http.classic.methods.HttpPut;
import org.apache.hc.client5.http.classic.methods.HttpUriRequestBase;
import org.apache.hc.client5.http.impl.classic.CloseableHttpClient;
import org.apache.hc.client5.http.impl.classic.HttpClients;
import org.apache.hc.core5.http.ContentType;
import org.apache.hc.core5.http.io.entity.EntityUtils;
import org.apache.hc.core5.http.io.entity.StringEntity;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Map;

public class WayfinderClient implements AutoCloseable {
    private final String baseUrl;
    private final CloseableHttpClient httpClient;
    private final ObjectMapper objectMapper;
    private final Map<String, String> defaultHeaders;

    public WayfinderClient(String baseUrl) {
        this(baseUrl, HttpClients.createDefault(), createDefaultObjectMapper(), Collections.emptyMap());
    }

    public WayfinderClient(
        String baseUrl,
        CloseableHttpClient httpClient,
        ObjectMapper objectMapper,
        Map<String, String> defaultHeaders
    ) {
        this.baseUrl = baseUrl == null ? "" : baseUrl.replaceAll("/+$", "");
        this.httpClient = httpClient != null ? httpClient : HttpClients.createDefault();
        this.objectMapper = objectMapper != null ? objectMapper : createDefaultObjectMapper();
        this.defaultHeaders = defaultHeaders == null
            ? Collections.emptyMap()
            : Collections.unmodifiableMap(new LinkedHashMap<>(defaultHeaders));
    }

    public static ObjectMapper createDefaultObjectMapper() {
        return new ObjectMapper()
            .registerModule(new JavaTimeModule())
            .configure(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES, false)
            .configure(SerializationFeature.WRITE_DATES_AS_TIMESTAMPS, false);
    }

    public <T> T execute(RouteDefinition route, Object body, Class<T> responseType, Map<String, String> headers) {
        String rawBody = send(route, body, headers);
        if (responseType == Void.class || rawBody == null || rawBody.isBlank()) {
            return null;
        }
        try {
            return objectMapper.readValue(rawBody, responseType);
        } catch (IOException e) {
            throw new WayfinderHttpException(0, "Failed to decode response JSON: " + e.getMessage(), rawBody, null, e);
        }
    }

    public <T> T execute(RouteDefinition route, Object body, TypeReference<T> responseType, Map<String, String> headers) {
        String rawBody = send(route, body, headers);
        if (rawBody == null || rawBody.isBlank()) {
            return null;
        }
        try {
            return objectMapper.readValue(rawBody, responseType);
        } catch (IOException e) {
            throw new WayfinderHttpException(0, "Failed to decode response JSON: " + e.getMessage(), rawBody, null, e);
        }
    }

    private String send(RouteDefinition route, Object body, Map<String, String> headers) {
        String fullUrl = resolveUrl(route.url());
        HttpUriRequestBase request = createRequest(route.method(), fullUrl);
        request.setHeader("Accept", "application/json");
        for (Map.Entry<String, String> h : defaultHeaders.entrySet()) {
            request.setHeader(h.getKey(), h.getValue());
        }
        if (headers != null) {
            for (Map.Entry<String, String> h : headers.entrySet()) {
                request.setHeader(h.getKey(), h.getValue());
            }
        }
        if (body != null) {
            try {
                String json = objectMapper.writeValueAsString(body);
                request.setEntity(new StringEntity(json, ContentType.APPLICATION_JSON));
            } catch (IOException e) {
                throw new WayfinderHttpException(0, "Failed to encode request JSON: " + e.getMessage(), null, null, e);
            }
        }

        try {
            return httpClient.execute(request, response -> {
                int status = response.getCode();
                String respBody = response.getEntity() != null
                    ? EntityUtils.toString(response.getEntity(), StandardCharsets.UTF_8)
                    : "";
                if (status < 200 || status >= 300) {
                    Map<String, java.util.List<String>> valErrors = status == 422
                        ? WayfinderHttpException.parseValidationErrors(respBody)
                        : null;
                    String msg = WayfinderHttpException.extractMessage(respBody, "HTTP " + status);
                    throw new WayfinderHttpException(status, msg, respBody, valErrors, null);
                }
                return respBody;
            });
        } catch (WayfinderHttpException e) {
            throw e;
        } catch (IOException e) {
            throw new WayfinderHttpException(0, "HTTP request failed: " + e.getMessage(), null, null, e);
        }
    }

    private String resolveUrl(String path) {
        if (path.startsWith("http://") || path.startsWith("https://")) {
            return path;
        }
        if (path.startsWith("//")) {
            return "https:" + path;
        }
        String normalized = path.startsWith("/") ? path : "/" + path;
        return baseUrl + normalized;
    }

    private HttpUriRequestBase createRequest(HttpMethod method, String uri) {
        return switch (method) {
            case POST -> new HttpPost(uri);
            case PUT -> new HttpPut(uri);
            case PATCH -> new HttpPatch(uri);
            case DELETE -> new HttpDelete(uri);
            case HEAD -> new HttpHead(uri);
            case OPTIONS -> new HttpOptions(uri);
            default -> new HttpGet(uri);
        };
    }

    @Override
    public void close() throws IOException {
        httpClient.close();
    }
}
`, javashared.GeneratedFileHeader, basePkg)
}

func renderApacheWayfinderHttp(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

public final class WayfinderHttp {
    private static volatile WayfinderClient defaultClient = new WayfinderClient("");

    private WayfinderHttp() {}

    public static void configure(WayfinderClient client) {
        if (client != null) {
            defaultClient = client;
        }
    }

    public static void configure(String baseUrl) {
        defaultClient = new WayfinderClient(baseUrl);
    }

    public static WayfinderClient getInstance() {
        return defaultClient;
    }
}
`, javashared.GeneratedFileHeader, basePkg)
}
