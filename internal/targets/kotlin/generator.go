package kotlin

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

// Generator emits a standalone Gradle Kotlin / Retrofit client library.
type Generator struct{}

// New returns a new Kotlin/Retrofit target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetKotlin }
func (g *Generator) Aliases() []string   { return nil }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/kotlin" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	basePkg := kotlinshared.DeriveKotlinPackage(opts, shared.ModulePrefix)
	projectName := kotlinshared.DeriveProjectName(opts, outputPath, "wayfinder-client")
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

	settingsPath := filepath.Join(outputPath, "settings.gradle.kts")
	if err := target.WriteFileWithDirs(settingsPath, kotlinshared.RenderSettingsGradle(projectName)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, settingsPath)

	buildGradlePath := filepath.Join(outputPath, "build.gradle.kts")
	if err := target.WriteFileWithDirs(buildGradlePath, renderBuildGradle(opts, basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, buildGradlePath)

	runtimePath := filepath.Join(wayfinderDir, "Wayfinder.kt")
	if err := target.WriteFileWithDirs(runtimePath, kotlinshared.RenderWayfinderRuntimeKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	clientPath := filepath.Join(wayfinderDir, "WayfinderClient.kt")
	if err := target.WriteFileWithDirs(clientPath, renderWayfinderClientKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientPath)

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

	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateKotlinActions(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateKotlinNamedRoutes(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetKotlin,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}

func renderBuildGradle(opts target.TargetOptions, kotlinPkg string) string {
	kotlinVer := opts.OptionString("kotlin_version", "2.0.21")
	retrofitVer := opts.OptionString("retrofit_version", "2.11.0")
	okhttpVer := opts.OptionString("okhttp_version", "4.12.0")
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
    api("com.squareup.retrofit2:retrofit:%s")
    api("com.squareup.retrofit2:converter-kotlinx-serialization:%s")
    api("com.squareup.okhttp3:okhttp:%s")
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:%s")
    api("org.jetbrains.kotlinx:kotlinx-coroutines-core:%s")
}

kotlin {
    jvmToolchain(17)
}
`, kotlinVer, kotlinVer, kotlinPkg, version, retrofitVer, retrofitVer, okhttpVer, serializationVer, coroutinesVer) +
		target.RenderGradlePublishExtras(opts, "wayfinder-kotlin-client", "Auto-generated Goravel Wayfinder Kotlin/Retrofit client.")
}

func renderWayfinderClientKt(basePkg string) string {
	return fmt.Sprintf(`%spackage %s.wayfinder

import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import retrofit2.HttpException
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory

class WayfinderClient(
    val retrofit: Retrofit,
) {
    fun <T> create(service: Class<T>): T = retrofit.create(service)

    suspend fun <T> execute(block: suspend () -> T): T {
        try {
            return block()
        } catch (e: HttpException) {
            val rawBody = runCatching { e.response()?.errorBody()?.string() }.getOrNull()
            throw WayfinderHttpException.fromStatus(
                statusCode = e.code(),
                rawBody = rawBody,
                fallbackMessage = e.message(),
                cause = e,
            )
        }
    }

    companion object {
        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            explicitNulls = false
            coerceInputValues = true
        }

        fun build(
            baseUrl: String,
            okHttpClient: OkHttpClient = OkHttpClient.Builder().build(),
            json: Json = defaultJson,
        ): WayfinderClient {
            val normalizedBase = if (baseUrl.endsWith("/")) baseUrl else "$baseUrl/"
            val retrofit = Retrofit.Builder()
                .baseUrl(normalizedBase)
                .client(okHttpClient)
                .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
                .build()
            return WayfinderClient(retrofit)
        }
    }
}

object WayfinderHttp {
    @Volatile
    private var defaultClient: WayfinderClient? = null

    fun configure(
        baseUrl: String,
        okHttpClient: OkHttpClient = OkHttpClient.Builder().build(),
        json: Json = WayfinderClient.defaultJson,
    ): WayfinderClient {
        val client = WayfinderClient.build(baseUrl, okHttpClient, json)
        defaultClient = client
        return client
    }

    fun configure(client: WayfinderClient) {
        defaultClient = client
    }

    val instance: WayfinderClient
        get() = defaultClient ?: error(
            "WayfinderHttp is not configured. Call WayfinderHttp.configure(baseUrl) or pass a WayfinderClient instance."
        )
}
`, kotlinshared.GeneratedFileHeader, basePkg)
}
