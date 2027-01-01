package examples

import (
	"fmt"

	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

func buildKotlinRetrofitExamples(in Input, sample SampleContext) []Example {
	basePkg := kotlinshared.DeriveKotlinPackage(in.Options, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure Retrofit & WayfinderClient
package %s.examples

import %s.wayfinder.WayfinderClient

fun createClient(): WayfinderClient {
    return WayfinderClient.create(
        baseUrl = "http://localhost:3000/",
        headers = mapOf(
            "Accept" to "application/json",
            "Authorization" to "Bearer <your-token>",
        ),
    )
}
`, basePkg, basePkg)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
package %s.examples

import %s.wayfinder.QueryOptions
import %s.wayfinder.RouteDefinition
import %s.wayfinder.queryParams
import %s.wayfinder.setUrlDefaults

fun buildSampleRoutes() {
    setUrlDefaults(mapOf("locale" to "en"))

    // List endpoint: %s %s
    val listUrl = "%s" + queryParams(QueryOptions(query = mapOf("page" to 2, "limit" to 20)))
    println("List URL: $listUrl")

    // Detail endpoint: %s %s
    val detailRoute = RouteDefinition(url = "%s", method = "GET")
    println("Detail route: $detailRoute")

    // Named route: %s
    println("Named route URL: %s")
}
`, basePkg, basePkg, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (Retrofit suspend functions)
package %s.examples

import kotlinx.coroutines.runBlocking
import %s.wayfinder.WayfinderClient

fun runRequests() = runBlocking {
    val client = WayfinderClient.create(baseUrl = "http://localhost:3000/")

    // Instantiate generated Retrofit service interfaces from %s.actions.*:
    // 1. GET list:   %s %s
    // 2. GET detail: %s %s
    // 3. Create:     %s %s
    // 4. Update:     %s %s
    // 5. Delete:     %s %s
    println("Retrofit client ready: ${client.retrofit.baseUrl()}")
}
`, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL,
		sample.Detail.Method, sample.Detail.TemplateURL,
		sample.Create.Method, sample.Create.TemplateURL,
		sample.Update.Method, sample.Update.TemplateURL,
		sample.Delete.Method, sample.Delete.TemplateURL)

	errCode := fmt.Sprintf(`// 04 - Error Handling: handling Retrofit HttpException & 422 validation errors
package %s.examples

import retrofit2.HttpException
import %s.wayfinder.WayfinderHttpException

suspend fun callSafely(block: suspend () -> Unit) {
    try {
        block()
    } catch (e: WayfinderHttpException) {
        println("HTTP ${e.statusCode}: ${e.message}")
        if (e.statusCode == 422) {
            println("Validation errors: ${e.validationErrors}")
        }
    } catch (e: HttpException) {
        println("Retrofit HTTP ${e.code()}: ${e.response()?.errorBody()?.string()}")
    }
}
`, basePkg, basePkg)

	extraCode := fmt.Sprintf(`// 05 - Coroutines, OkHttp Interceptors & kotlinx.serialization
package %s.examples

import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import okhttp3.OkHttpClient
import %s.wayfinder.WayfinderClient

suspend fun fetchConcurrently() = coroutineScope {
    val okHttp = OkHttpClient.Builder()
        .addInterceptor { chain ->
            val req = chain.request().newBuilder()
                .header("Authorization", "Bearer <dynamic-token>")
                .build()
            chain.proceed(req)
        }
        .build()

    val client = WayfinderClient.create(baseUrl = "http://localhost:3000/", okHttpClient = okHttp)

    val listDeferred = async { "%s" }
    val detailDeferred = async { "%s" }
    println("Prepared concurrent calls on ${client.retrofit.baseUrl()}: ${listDeferred.await()}, ${detailDeferred.await()}")
}
`, basePkg, basePkg, sample.List.SampleURL, sample.Detail.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.kt", "Quickstart & Retrofit Setup", "Create a `WayfinderClient` with base URL and default headers.", "kotlin", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.kt", "Route & URL Helpers", "Build query strings and `RouteDefinition` instances with global URL defaults.", "kotlin", routesCode, false),
		makeExample("http-requests", "03_http_requests.kt", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Invoke generated Retrofit `suspend` service methods inside a coroutine scope.", "kotlin", httpCode, false),
		makeExample("error-handling", "04_error_handling.kt", "Error Handling & 422 Validation", "Catch `WayfinderHttpException` and Retrofit `HttpException` to inspect 422 validation errors.", "kotlin", errCode, false),
		makeExample("coroutines-interceptors", "05_coroutines_and_interceptors.kt", "Coroutines & OkHttp Interceptors", "Customize `OkHttpClient` interceptors and fan out calls with `async`/`await`.", "kotlin", extraCode, false),
	}
}

func buildKotlinKtorExamples(in Input, sample SampleContext) []Example {
	basePkg := kotlinshared.DeriveKotlinPackage(in.Options, in.ModulePrefix)

	quickstart := fmt.Sprintf(`// 01 - Quickstart: configure Ktor WayfinderClient
package %s.examples

import %s.wayfinder.WayfinderClient

fun createClient(): WayfinderClient {
    return WayfinderClient(
        baseUrl = "http://localhost:3000",
        defaultHeaders = mapOf(
            "Accept" to "application/json",
            "Authorization" to "Bearer <your-token>",
        ),
    )
}
`, basePkg, basePkg)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers
package %s.examples

import %s.wayfinder.QueryOptions
import %s.wayfinder.RouteDefinition
import %s.wayfinder.queryParams
import %s.wayfinder.setUrlDefaults

fun buildSampleRoutes() {
    setUrlDefaults(mapOf("locale" to "en"))

    // List endpoint: %s %s
    val listUrl = "%s" + queryParams(QueryOptions(query = mapOf("page" to 2, "limit" to 20)))
    println("List URL: $listUrl")

    // Detail endpoint: %s %s
    val detailRoute = RouteDefinition(url = "%s", method = "GET")
    println("Detail route: $detailRoute")

    // Named route: %s
    println("Named route URL: %s")
}
`, basePkg, basePkg, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (Ktor Client suspend calls)
package %s.examples

import kotlinx.coroutines.runBlocking
import %s.wayfinder.RouteDefinition
import %s.wayfinder.WayfinderClient

fun runRequests() = runBlocking {
    val client = WayfinderClient(baseUrl = "http://localhost:3000")
    try {
        // 1. GET list:   %s %s
        // 2. GET detail: %s %s
        // 3. Create:     %s %s
        // 4. Update:     %s %s
        // 5. Delete:     %s %s
        val route = RouteDefinition(url = "%s", method = "GET")
        println("Ready to execute Ktor call for ${route.method} ${route.url}")
    } finally {
        client.close()
    }
}
`, basePkg, basePkg, basePkg,
		sample.List.Method, sample.List.TemplateURL,
		sample.Detail.Method, sample.Detail.TemplateURL,
		sample.Create.Method, sample.Create.TemplateURL,
		sample.Update.Method, sample.Update.TemplateURL,
		sample.Delete.Method, sample.Delete.TemplateURL,
		sample.List.SampleURL)

	errCode := fmt.Sprintf(`// 04 - Error Handling: catching WayfinderHttpException & 422 validation errors
package %s.examples

import %s.wayfinder.WayfinderHttpException

suspend fun callSafely(block: suspend () -> Unit) {
    try {
        block()
    } catch (e: WayfinderHttpException) {
        println("HTTP ${e.statusCode}: ${e.message}")
        if (e.statusCode == 422) {
            println("Validation errors: ${e.validationErrors}")
        }
    }
}
`, basePkg, basePkg)

	extraCode := fmt.Sprintf(`// 05 - Ktor HttpClient Engine Customization & Coroutines
package %s.examples

import io.ktor.client.HttpClient
import io.ktor.client.plugins.contentnegotiation.ContentNegotiation
import io.ktor.serialization.kotlinx.json.json
import kotlinx.serialization.json.Json
import %s.wayfinder.WayfinderClient

fun createCustomKtorClient(): WayfinderClient {
    val httpClient = HttpClient {
        install(ContentNegotiation) {
            json(Json { ignoreUnknownKeys = true })
        }
    }
    return WayfinderClient(
        baseUrl = "http://localhost:3000",
        httpClient = httpClient,
    )
}
`, basePkg, basePkg)

	return []Example{
		makeExample("quickstart", "01_quickstart.kt", "Quickstart & Ktor Client Setup", "Initialize `WayfinderClient` with base URL and default headers.", "kotlin", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.kt", "Route & URL Helpers", "Construct query parameters and `RouteDefinition` instances with global URL defaults.", "kotlin", routesCode, false),
		makeExample("http-requests", "03_http_requests.kt", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `suspend` HTTP calls via Ktor Client and close the client cleanly.", "kotlin", httpCode, false),
		makeExample("error-handling", "04_error_handling.kt", "Error Handling & 422 Validation", "Catch `WayfinderHttpException` to inspect HTTP status codes and 422 validation errors.", "kotlin", errCode, false),
		makeExample("ktor-customization", "05_ktor_engine_customization.kt", "Custom Ktor HttpClient & ContentNegotiation", "Inject a custom Ktor `HttpClient` with `kotlinx.serialization` JSON configuration.", "kotlin", extraCode, false),
	}
}
