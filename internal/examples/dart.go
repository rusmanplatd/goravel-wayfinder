package examples

import (
	"fmt"
)

func buildDartExamples(in Input, sample SampleContext) []Example {
	pkgName := in.Options.PackageName
	if pkgName == "" {
		pkgName = "wayfinder_client"
	}

	// 01_quickstart.dart
	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure WayfinderHttpClient with Dio
import 'package:dio/dio.dart';
import 'package:%s/%s.dart';

void main() {
  final dio = Dio(BaseOptions(
    baseUrl: 'http://localhost:3000',
    connectTimeout: const Duration(seconds: 15),
    receiveTimeout: const Duration(seconds: 15),
    headers: {
      'Accept': 'application/json',
      'Authorization': 'Bearer <your-token>',
    },
  ));

  final client = WayfinderHttpClient(dio: dio);
  print('Wayfinder Dart/Dio client ready: ${client.dio.options.baseUrl}');
}
`, pkgName, pkgName)

	// 02_routes_and_urls.dart
	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
import 'package:%s/%s.dart';

void main() {
  // Configure global URL defaults (e.g. locale or tenant)
  setUrlDefaults({'locale': 'en'});

  // Build query strings cleanly for %s %s
  final listUrl = '%s${queryParams(RouteQueryOptions(query: {'page': 2, 'limit': 20}))}';
  print('List URL: $listUrl');

  // Detail endpoint: %s %s
  print('Detail URL: %s');

  // Named route: %s
  print('Named route URL: %s');
}
`, pkgName, pkgName,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	// 03_http_requests.dart
	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
import 'package:dio/dio.dart';
import 'package:%s/%s.dart';

Future<void> main() async {
  final client = WayfinderHttpClient(
    dio: Dio(BaseOptions(baseUrl: 'http://localhost:3000')),
  );

  // 1. GET list: %s %s
  final list = await client.request<dynamic>(
    const RouteDefinition(url: '%s', method: 'get'),
    queryParameters: {'page': 1},
  );
  print('List: $list');

  // 2. GET detail: %s %s
  final item = await client.request<dynamic>(
    const RouteDefinition(url: '%s', method: 'get'),
  );
  print('Detail: $item');

  // 3. %s create: %s
  final created = await client.request<dynamic>(
    const RouteDefinition(url: '%s', method: '%s'),
    data: {'title': 'Hello Wayfinder'},
  );
  print('Created: $created');

  // 4. %s update: %s
  final updated = await client.request<dynamic>(
    const RouteDefinition(url: '%s', method: '%s'),
    data: {'title': 'Updated Title'},
  );
  print('Updated: $updated');

  // 5. %s delete: %s
  await client.request<void>(
    const RouteDefinition(url: '%s', method: '%s'),
  );
  print('Deleted successfully');
}
`, pkgName, pkgName,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, lowerMethod(sample.Create.Method),
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, lowerMethod(sample.Update.Method),
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, lowerMethod(sample.Delete.Method))

	// 04_error_handling.dart
	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderHttpException & 422 validation errors
import 'package:dio/dio.dart';
import 'package:%s/%s.dart';

Future<void> main() async {
  final client = WayfinderHttpClient(
    dio: Dio(BaseOptions(baseUrl: 'http://localhost:3000')),
  );

  try {
    await client.request<dynamic>(
      const RouteDefinition(url: '%s', method: '%s'),
      data: <String, dynamic>{},
    );
  } on WayfinderHttpException catch (e) {
    print('HTTP ${e.statusCode}: ${e.message}');
    if (e.statusCode == 422 && e.validationErrors != null) {
      print('Validation errors: ${e.validationErrors}');
    }
  }
}
`, pkgName, pkgName, sample.Create.SampleURL, lowerMethod(sample.Create.Method))

	// 05_dio_interceptors.dart
	extraCode := fmt.Sprintf(`// 05 - Dio Interceptors & CancelToken Support
import 'package:dio/dio.dart';
import 'package:%s/%s.dart';

Future<void> main() async {
  final dio = Dio(BaseOptions(baseUrl: 'http://localhost:3000'));
  dio.interceptors.add(InterceptorsWrapper(
    onRequest: (options, handler) {
      options.headers['Authorization'] = 'Bearer <refreshed-token>';
      handler.next(options);
    },
    onError: (err, handler) {
      print('Intercepted error on ${err.requestOptions.path}: ${err.message}');
      handler.next(err);
    },
  ));

  final client = WayfinderHttpClient(dio: dio);
  final cancelToken = CancelToken();

  // Pass cancelToken into any generated action call or client.request(...)
  final result = await client.request<dynamic>(
    const RouteDefinition(url: '%s', method: 'get'),
    cancelToken: cancelToken,
  );
  print('Result: $result');
}
`, pkgName, pkgName, sample.List.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.dart", "Quickstart & Dio Client Setup", "Configure `Dio` and `WayfinderHttpClient` with base URL, timeouts, and auth headers.", "dart", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.dart", "Route & URL Helpers", "Build query strings and configure global URL defaults using generated helpers.", "dart", routesCode, false),
		makeExample("http-requests", "03_http_requests.dart", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Perform typed `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` calls with `WayfinderHttpClient`.", "dart", httpCode, false),
		makeExample("error-handling", "04_error_handling.dart", "Error Handling & 422 Validation", "Catch `WayfinderHttpException` and inspect status codes and validation error maps.", "dart", errCode, false),
		makeExample("dio-interceptors", "05_dio_interceptors.dart", "Dio Interceptors & CancelToken", "Attach auth/logging interceptors and support request cancellation with `CancelToken`.", "dart", extraCode, false),
	}
}

func lowerMethod(m string) string {
	switch m {
	case "POST":
		return "post"
	case "PUT":
		return "put"
	case "PATCH":
		return "patch"
	case "DELETE":
		return "delete"
	default:
		return "get"
	}
}
