package spring

import (
	"fmt"
	"path/filepath"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/javashared"
)

func renderSpringBuildGradle(opts target.TargetOptions, javaPkg string) string {
	springVer := opts.OptionString("spring_version", "6.2.1")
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
    api("org.springframework:spring-web:%s")
    api("com.fasterxml.jackson.core:jackson-databind:%s")
    api("com.fasterxml.jackson.datatype:jackson-datatype-jsr310:%s")
}
`, javaPkg, version, javaVer, springVer, jacksonVer, jacksonVer) +
		target.RenderGradlePublishExtras(opts, "wayfinder-spring-client", "Auto-generated Goravel Wayfinder Spring RestClient client.")
}

func writeSpringClientFiles(wayfinderDir, basePkg string) ([]string, error) {
	files := map[string]string{
		"WayfinderClient.java": renderSpringWayfinderClient(basePkg),
		"WayfinderHttp.java":   renderSpringWayfinderHttp(basePkg),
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

func renderSpringWayfinderClient(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import org.springframework.core.ParameterizedTypeReference;
import org.springframework.http.MediaType;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientResponseException;

import java.util.List;
import java.util.Map;

public class WayfinderClient {
    private final RestClient restClient;

    public WayfinderClient(RestClient restClient) {
        this.restClient = restClient != null ? restClient : RestClient.create();
    }

    public WayfinderClient(RestClient.Builder builder) {
        this.restClient = builder != null ? builder.build() : RestClient.create();
    }

    public WayfinderClient(String baseUrl) {
        RestClient.Builder builder = RestClient.builder();
        if (baseUrl != null && !baseUrl.isBlank()) {
            builder.baseUrl(baseUrl.replaceAll("/+$", ""));
        }
        this.restClient = builder.build();
    }

    public RestClient getRestClient() {
        return restClient;
    }

    public <T> T execute(RouteDefinition route, Object body, Class<T> responseType, Map<String, String> headers) {
        try {
            RestClient.RequestBodySpec spec = prepare(route, body, headers);
            if (responseType == Void.class) {
                spec.retrieve().toBodilessEntity();
                return null;
            }
            return spec.retrieve().body(responseType);
        } catch (RestClientResponseException e) {
            throw translateException(e);
        }
    }

    public <T> T execute(
        RouteDefinition route,
        Object body,
        ParameterizedTypeReference<T> responseType,
        Map<String, String> headers
    ) {
        try {
            return prepare(route, body, headers).retrieve().body(responseType);
        } catch (RestClientResponseException e) {
            throw translateException(e);
        }
    }

    private RestClient.RequestBodySpec prepare(RouteDefinition route, Object body, Map<String, String> headers) {
        org.springframework.http.HttpMethod springMethod =
            org.springframework.http.HttpMethod.valueOf(route.method().name());
        RestClient.RequestBodySpec spec = restClient
            .method(springMethod)
            .uri(route.url())
            .accept(MediaType.APPLICATION_JSON);

        if (headers != null) {
            for (Map.Entry<String, String> h : headers.entrySet()) {
                spec.header(h.getKey(), h.getValue());
            }
        }
        if (body != null) {
            spec.contentType(MediaType.APPLICATION_JSON).body(body);
        }
        return spec;
    }

    private WayfinderHttpException translateException(RestClientResponseException e) {
        int status = e.getStatusCode().value();
        String rawBody = e.getResponseBodyAsString();
        Map<String, List<String>> valErrors = status == 422
            ? WayfinderHttpException.parseValidationErrors(rawBody)
            : null;
        String msg = WayfinderHttpException.extractMessage(rawBody, e.getMessage());
        return new WayfinderHttpException(status, msg, rawBody, valErrors, e);
    }
}
`, javashared.GeneratedFileHeader, basePkg)
}

func renderSpringWayfinderHttp(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder;

import org.springframework.web.client.RestClient;

public final class WayfinderHttp {
    private static volatile WayfinderClient defaultClient = new WayfinderClient("");

    private WayfinderHttp() {}

    public static void configure(WayfinderClient client) {
        if (client != null) {
            defaultClient = client;
        }
    }

    public static void configure(RestClient.Builder builder) {
        defaultClient = new WayfinderClient(builder);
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
