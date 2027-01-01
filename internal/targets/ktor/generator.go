package ktor

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

// Generator emits a standalone Gradle Kotlin library using Ktor Client 3.x, Coroutines, and kotlinx.serialization.
type Generator struct{}

// New returns a new Kotlin/Ktor Client target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetKtor }
func (g *Generator) Aliases() []string   { return []string{"kotlin-ktor"} }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/ktor" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	basePkg := kotlinshared.DeriveKotlinPackage(opts, shared.ModulePrefix)
	projectName := kotlinshared.DeriveProjectName(opts, outputPath, "wayfinder-ktor-client")
	kotlinSrcRoot := filepath.Join(outputPath, "src", "main", "kotlin")
	pkgRoot := filepath.Join(kotlinSrcRoot, kotlinshared.PackageToDir(basePkg))

	wayfinderDir := filepath.Join(pkgRoot, "wayfinder")
	typesDir := filepath.Join(pkgRoot, "types")
	actionsDir := filepath.Join(pkgRoot, "actions")
	routesDir := filepath.Join(pkgRoot, "routes")

	cleanDirs := []string{wayfinderDir}
	if !opts.SkipTypes {
		cleanDirs = append(cleanDirs, typesDir)
	}
	if !opts.SkipActions {
		cleanDirs = append(cleanDirs, actionsDir)
	}
	if !opts.SkipRoutes {
		cleanDirs = append(cleanDirs, routesDir)
	}
	if err := target.CleanManagedDirs(cleanDirs...); err != nil {
		return nil, err
	}

	var generatedFiles []string

	// 1. Gradle manifests
	settingsPath := filepath.Join(outputPath, "settings.gradle.kts")
	if err := target.WriteFileWithDirs(settingsPath, kotlinshared.RenderSettingsGradle(projectName)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, settingsPath)

	buildGradlePath := filepath.Join(outputPath, "build.gradle.kts")
	if err := target.WriteFileWithDirs(buildGradlePath, renderKtorBuildGradle(opts, basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, buildGradlePath)

	// 2. Shared Wayfinder.kt + Ktor WayfinderClient.kt
	runtimePath := filepath.Join(wayfinderDir, "Wayfinder.kt")
	if err := target.WriteFileWithDirs(runtimePath, kotlinshared.RenderWayfinderRuntimeKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	clientPath := filepath.Join(wayfinderDir, "WayfinderClient.kt")
	if err := target.WriteFileWithDirs(clientPath, renderKtorClientKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientPath)

	// 3. Shared Kotlin @Serializable models & enums
	typesCount := 0
	var typePkgMap kotlinshared.TypePkgMap
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, pkgMap, err := kotlinshared.GenerateTypes(kotlinSrcRoot, basePkg, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		typePkgMap = pkgMap
	}

	// 4. Ktor controller actions
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateKtorActions(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Ktor named routes
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateKtorNamedRoutes(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetKtor,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}

func renderKtorBuildGradle(opts target.TargetOptions, kotlinPkg string) string {
	kotlinVer := opts.OptionString("kotlin_version", "2.0.21")
	ktorVer := opts.OptionString("ktor_version", "3.1.0")
	serializationVer := opts.OptionString("serialization_version", "1.7.3")
	coroutinesVer := opts.OptionString("coroutines_version", "1.9.0")
	version := opts.PackageVersion
	if version == "" {
		version = "0.1.0"
	}

	return fmt.Sprintf(`plugins {
    kotlin("jvm") version %q
    kotlin("plugin.serialization") version %q
    `+"`maven-publish`"+`
}

group = %q
version = %q

repositories {
    mavenCentral()
}

dependencies {
    api("io.ktor:ktor-client-core:%s")
    api("io.ktor:ktor-client-cio:%s")
    api("io.ktor:ktor-client-content-negotiation:%s")
    api("io.ktor:ktor-serialization-kotlinx-json:%s")
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:%s")
    api("org.jetbrains.kotlinx:kotlinx-coroutines-core:%s")
}

kotlin {
    jvmToolchain(17)
}
`, kotlinVer, kotlinVer, kotlinPkg, version, ktorVer, ktorVer, ktorVer, ktorVer, serializationVer, coroutinesVer) +
		target.RenderGradlePublishExtras(opts, "wayfinder-ktor-client", "Auto-generated Goravel Wayfinder Kotlin/Ktor client.")
}

func renderKtorClientKt(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder

import io.ktor.client.HttpClient
import io.ktor.client.call.body
import io.ktor.client.engine.HttpClientEngine
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.contentnegotiation.ContentNegotiation
import io.ktor.client.request.header
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.HttpMethod as KtorHttpMethod
import io.ktor.http.contentType
import io.ktor.http.isSuccess
import io.ktor.serialization.kotlinx.json.json
import kotlinx.serialization.json.Json
import java.io.Closeable

class WayfinderClient(
    val baseUrl: String = "",
    val httpClient: HttpClient = createDefaultHttpClient(),
    val defaultHeaders: Map<String, String> = emptyMap(),
) : Closeable {

    fun resolveUrl(path: String): String {
        if (path.startsWith("http://") || path.startsWith("https://")) return path
        if (path.startsWith("//")) return "https:$path"
        val normalizedBase = baseUrl.trimEnd('/')
        val normalizedPath = if (path.startsWith("/")) path else "/$path"
        return normalizedBase + normalizedPath
    }

    suspend fun sendRaw(
        route: RouteDefinition,
        body: Any? = null,
        headers: Map<String, String> = emptyMap(),
    ): HttpResponse {
        val response = httpClient.request(resolveUrl(route.url)) {
            method = KtorHttpMethod.parse(route.method.value)
            header("Accept", "application/json")
            defaultHeaders.forEach { (k, v) -> header(k, v) }
            headers.forEach { (k, v) -> header(k, v) }
            if (body != null) {
                contentType(ContentType.Application.Json)
                setBody(body)
            }
        }
        if (!response.status.isSuccess()) {
            val rawBody = runCatching { response.bodyAsText() }.getOrNull()
            throw WayfinderHttpException.fromStatus(
                statusCode = response.status.value,
                rawBody = rawBody,
                fallbackMessage = response.status.description,
            )
        }
        return response
    }

    suspend inline fun <reified T> request(
        route: RouteDefinition,
        body: Any? = null,
        headers: Map<String, String> = emptyMap(),
    ): T {
        val response = sendRaw(route, body, headers)
        return response.body()
    }

    suspend fun requestUnit(
        route: RouteDefinition,
        body: Any? = null,
        headers: Map<String, String> = emptyMap(),
    ) {
        sendRaw(route, body, headers)
    }

    override fun close() {
        httpClient.close()
    }

    companion object {
        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            explicitNulls = false
            coerceInputValues = true
        }

        fun createDefaultHttpClient(
            engine: HttpClientEngine = CIO.create(),
            json: Json = defaultJson,
        ): HttpClient = HttpClient(engine) {
            install(ContentNegotiation) {
                json(json)
            }
        }
    }
}

object WayfinderHttp {
    @Volatile
    private var defaultClient: WayfinderClient = WayfinderClient()

    fun configure(
        baseUrl: String,
        httpClient: HttpClient = WayfinderClient.createDefaultHttpClient(),
        defaultHeaders: Map<String, String> = emptyMap(),
    ): WayfinderClient {
        val client = WayfinderClient(baseUrl, httpClient, defaultHeaders)
        defaultClient = client
        return client
    }

    fun configure(client: WayfinderClient) {
        defaultClient = client
    }

    val instance: WayfinderClient
        get() = defaultClient
}
`, kotlinshared.GeneratedFileHeader, basePkg)
}
