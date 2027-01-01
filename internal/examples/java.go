package examples

import (
	"fmt"

	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/javashared"
)

func buildJavaApacheExamples(in Input, sample SampleContext) []Example {
	basePkg := javashared.DeriveJavaPackage(in.Options, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure WayfinderClient (Apache HttpClient 5)
package %s.examples;

import java.util.Map;
import %s.wayfinder.WayfinderClient;

public class QuickstartExample {
    public static void main(String[] args) throws Exception {
        try (WayfinderClient client = new WayfinderClient(
            "http://localhost:3000",
            Map.of(
                "Accept", "application/json",
                "Authorization", "Bearer <your-token>"
            )
        )) {
            System.out.println("Wayfinder Java (Apache HttpClient 5) client ready: " + client.getBaseUrl());
        }
    }
}
`, basePkg, basePkg)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
package %s.examples;

import java.util.Map;
import %s.wayfinder.QueryOptions;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderUrl;

public class RoutesExample {
    public static void main(String[] args) {
        WayfinderUrl.setUrlDefaults(Map.of("locale", "en"));

        // List endpoint: %s %s
        String listUrl = "%s" + WayfinderUrl.queryParams(QueryOptions.of(Map.of("page", 2, "limit", 20)));
        System.out.println("List URL: " + listUrl);

        // Detail endpoint: %s %s
        RouteDefinition detail = new RouteDefinition("%s", "GET");
        System.out.println("Detail route: " + detail.method() + " " + detail.url());

        // Named route: %s
        System.out.println("Named route URL: %s");
    }
}
`, basePkg, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
package %s.examples;

import java.util.Map;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderClient;

public class HttpRequestsExample {
    public static void main(String[] args) throws Exception {
        try (WayfinderClient client = new WayfinderClient("http://localhost:3000")) {
            // 1. GET list: %s %s
            Object list = client.execute(new RouteDefinition("%s", "GET"), null, Object.class);
            System.out.println("List: " + list);

            // 2. GET detail: %s %s
            Object item = client.execute(new RouteDefinition("%s", "GET"), null, Object.class);
            System.out.println("Detail: " + item);

            // 3. %s create: %s
            Object created = client.execute(
                new RouteDefinition("%s", "%s"),
                Map.of("title", "Hello Wayfinder"),
                Object.class
            );
            System.out.println("Created: " + created);

            // 4. %s update: %s
            Object updated = client.execute(
                new RouteDefinition("%s", "%s"),
                Map.of("title", "Updated Title"),
                Object.class
            );
            System.out.println("Updated: " + updated);

            // 5. %s delete: %s
            client.executeVoid(new RouteDefinition("%s", "%s"), null);
            System.out.println("Deleted successfully");
        }
    }
}
`, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, sample.Create.Method,
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, sample.Update.Method,
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, sample.Delete.Method)

	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderHttpException & 422 validation errors
package %s.examples;

import java.util.Map;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderClient;
import %s.wayfinder.WayfinderHttpException;

public class ErrorHandlingExample {
    public static void main(String[] args) throws Exception {
        try (WayfinderClient client = new WayfinderClient("http://localhost:3000")) {
            client.execute(new RouteDefinition("%s", "%s"), Map.of(), Object.class);
        } catch (WayfinderHttpException ex) {
            System.err.println("HTTP " + ex.getStatusCode() + ": " + ex.getMessage());
            if (ex.getStatusCode() == 422 && ex.getValidationErrors() != null) {
                System.err.println("Validation errors: " + ex.getValidationErrors());
            }
        }
    }
}
`, basePkg, basePkg, basePkg, basePkg, sample.Create.SampleURL, sample.Create.Method)

	extraCode := fmt.Sprintf(`// 05 - Custom Jackson ObjectMapper & Apache CloseableHttpClient
package %s.examples;

import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import org.apache.hc.client5.http.impl.classic.CloseableHttpClient;
import org.apache.hc.client5.http.impl.classic.HttpClients;
import java.util.Map;
import %s.wayfinder.WayfinderClient;

public class CustomClientExample {
    public static WayfinderClient createCustomClient() {
        ObjectMapper mapper = new ObjectMapper()
            .registerModule(new JavaTimeModule())
            .configure(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES, false);

        CloseableHttpClient httpClient = HttpClients.createDefault();
        return new WayfinderClient("http://localhost:3000", httpClient, mapper, Map.of());
    }
}
`, basePkg, basePkg)

	return []Example{
		makeExample("quickstart", "01_quickstart.java", "Quickstart & Apache HttpClient 5 Setup", "Create a `WayfinderClient` with base URL and default headers in a try-with-resources block.", "java", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.java", "Route & URL Helpers", "Build query strings and `RouteDefinition` records with global URL defaults.", "java", routesCode, false),
		makeExample("http-requests", "03_http_requests.java", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` calls with Jackson serialization.", "java", httpCode, false),
		makeExample("error-handling", "04_error_handling.java", "Error Handling & 422 Validation", "Catch `WayfinderHttpException` and inspect HTTP status codes and 422 validation errors.", "java", errCode, false),
		makeExample("jackson-custom-client", "05_custom_client_and_jackson.java", "Custom ObjectMapper & CloseableHttpClient", "Provide a custom Jackson `ObjectMapper` and Apache `CloseableHttpClient`.", "java", extraCode, false),
	}
}

func buildJavaSpringExamples(in Input, sample SampleContext) []Example {
	basePkg := javashared.DeriveJavaPackage(in.Options, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure WayfinderClient (Spring 6.1+ RestClient)
package %s.examples;

import java.util.Map;
import %s.wayfinder.WayfinderClient;

public class QuickstartExample {
    public static void main(String[] args) {
        WayfinderClient client = new WayfinderClient(
            "http://localhost:3000",
            Map.of(
                "Accept", "application/json",
                "Authorization", "Bearer <your-token>"
            )
        );
        System.out.println("Wayfinder Spring RestClient ready: " + client.getBaseUrl());
    }
}
`, basePkg, basePkg)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
package %s.examples;

import java.util.Map;
import %s.wayfinder.QueryOptions;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderUrl;

public class RoutesExample {
    public static void main(String[] args) {
        WayfinderUrl.setUrlDefaults(Map.of("locale", "en"));

        // List endpoint: %s %s
        String listUrl = "%s" + WayfinderUrl.queryParams(QueryOptions.of(Map.of("page", 2, "limit", 20)));
        System.out.println("List URL: " + listUrl);

        // Detail endpoint: %s %s
        RouteDefinition detail = new RouteDefinition("%s", "GET");
        System.out.println("Detail route: " + detail.method() + " " + detail.url());

        // Named route: %s
        System.out.println("Named route URL: %s");
    }
}
`, basePkg, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (Spring RestClient)
package %s.examples;

import java.util.Map;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderClient;

public class HttpRequestsExample {
    public static void main(String[] args) {
        WayfinderClient client = new WayfinderClient("http://localhost:3000");

        // 1. GET list: %s %s
        Object list = client.execute(new RouteDefinition("%s", "GET"), null, Object.class);
        System.out.println("List: " + list);

        // 2. GET detail: %s %s
        Object item = client.execute(new RouteDefinition("%s", "GET"), null, Object.class);
        System.out.println("Detail: " + item);

        // 3. %s create: %s
        Object created = client.execute(
            new RouteDefinition("%s", "%s"),
            Map.of("title", "Hello Wayfinder"),
            Object.class
        );
        System.out.println("Created: " + created);

        // 4. %s update: %s
        Object updated = client.execute(
            new RouteDefinition("%s", "%s"),
            Map.of("title", "Updated Title"),
            Object.class
        );
        System.out.println("Updated: " + updated);

        // 5. %s delete: %s
        client.executeVoid(new RouteDefinition("%s", "%s"), null);
        System.out.println("Deleted successfully");
    }
}
`, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, sample.Create.Method,
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, sample.Update.Method,
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, sample.Delete.Method)

	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderHttpException & 422 validation errors
package %s.examples;

import java.util.Map;
import %s.wayfinder.RouteDefinition;
import %s.wayfinder.WayfinderClient;
import %s.wayfinder.WayfinderHttpException;

public class ErrorHandlingExample {
    public static void main(String[] args) {
        WayfinderClient client = new WayfinderClient("http://localhost:3000");
        try {
            client.execute(new RouteDefinition("%s", "%s"), Map.of(), Object.class);
        } catch (WayfinderHttpException ex) {
            System.err.println("HTTP " + ex.getStatusCode() + ": " + ex.getMessage());
            if (ex.getStatusCode() == 422 && ex.getValidationErrors() != null) {
                System.err.println("Validation errors: " + ex.getValidationErrors());
            }
        }
    }
}
`, basePkg, basePkg, basePkg, basePkg, sample.Create.SampleURL, sample.Create.Method)

	extraCode := fmt.Sprintf(`// 05 - Spring Bean Configuration with RestClient.Builder
package %s.examples;

import org.springframework.web.client.RestClient;
import %s.wayfinder.WayfinderClient;

public class SpringConfigExample {
    public WayfinderClient wayfinderClient(RestClient.Builder builder) {
        RestClient restClient = builder
            .baseUrl("http://localhost:3000")
            .defaultHeader("Authorization", "Bearer <your-token>")
            .build();
        return new WayfinderClient("http://localhost:3000", restClient);
    }
}
`, basePkg, basePkg)

	return []Example{
		makeExample("quickstart", "01_quickstart.java", "Quickstart & Spring RestClient Setup", "Initialize `WayfinderClient` with base URL and default headers.", "java", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.java", "Route & URL Helpers", "Build query strings and `RouteDefinition` records with global URL defaults.", "java", routesCode, false),
		makeExample("http-requests", "03_http_requests.java", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute synchronous `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` calls via Spring `RestClient`.", "java", httpCode, false),
		makeExample("error-handling", "04_error_handling.java", "Error Handling & 422 Validation", "Catch `WayfinderHttpException` to inspect HTTP status codes and 422 validation errors.", "java", errCode, false),
		makeExample("spring-bean-config", "05_spring_bean_config.java", "Spring Bean & RestClient.Builder", "Wire `WayfinderClient` as a Spring Bean using an injected `RestClient.Builder`.", "java", extraCode, false),
	}
}
