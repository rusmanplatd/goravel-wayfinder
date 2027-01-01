package examples

import (
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

// NormalizeTarget maps target aliases to canonical Wayfinder target names.
func NormalizeTarget(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", contracts.TargetTypeScript, "typescript":
		return contracts.TargetTypeScript
	case contracts.TargetDart:
		return contracts.TargetDart
	case contracts.TargetGo, "golang":
		return contracts.TargetGo
	case contracts.TargetKotlin:
		return contracts.TargetKotlin
	case contracts.TargetKtor, "kotlin-ktor":
		return contracts.TargetKtor
	case contracts.TargetSwift:
		return contracts.TargetSwift
	case contracts.TargetAlamofire, "swift-alamofire":
		return contracts.TargetAlamofire
	case contracts.TargetJava, "apache-httpclient":
		return contracts.TargetJava
	case contracts.TargetSpring, "spring-restclient":
		return contracts.TargetSpring
	case contracts.TargetPython, "requests", "python-requests":
		return contracts.TargetPython
	case contracts.TargetAiohttp, "python-aiohttp":
		return contracts.TargetAiohttp
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// TargetLabel returns a human-friendly display label for a canonical target name.
func TargetLabel(targetName string) string {
	switch NormalizeTarget(targetName) {
	case contracts.TargetTypeScript:
		return "TypeScript"
	case contracts.TargetDart:
		return "Dart / Dio"
	case contracts.TargetGo:
		return "Go / net/http"
	case contracts.TargetKotlin:
		return "Kotlin / Retrofit"
	case contracts.TargetKtor:
		return "Kotlin / Ktor"
	case contracts.TargetSwift:
		return "Swift / URLSession"
	case contracts.TargetAlamofire:
		return "Swift / Alamofire"
	case contracts.TargetJava:
		return "Java / Apache HttpClient"
	case contracts.TargetSpring:
		return "Java / Spring RestClient"
	case contracts.TargetPython:
		return "Python / requests"
	case contracts.TargetAiohttp:
		return "Python / aiohttp"
	default:
		name := strings.TrimSpace(targetName)
		if name == "" {
			return "TypeScript"
		}
		return strings.ToUpper(name[:1]) + name[1:]
	}
}

// BuildExamples generates the target-specific dynamic example suite shared by
// <target-path>/README.md and the Explorer Playground (playground/examples/*).
func BuildExamples(in Input) []Example {
	canon := NormalizeTarget(in.Target)
	sample := BuildSampleContext(in)

	switch canon {
	case contracts.TargetTypeScript:
		return buildTypeScriptExamples(in, sample)
	case contracts.TargetGo:
		return buildGoExamples(in, sample)
	case contracts.TargetDart:
		return buildDartExamples(in, sample)
	case contracts.TargetPython:
		return buildPythonRequestsExamples(in, sample)
	case contracts.TargetAiohttp:
		return buildPythonAiohttpExamples(in, sample)
	case contracts.TargetKotlin:
		return buildKotlinRetrofitExamples(in, sample)
	case contracts.TargetKtor:
		return buildKotlinKtorExamples(in, sample)
	case contracts.TargetSwift:
		return buildSwiftURLSessionExamples(in, sample)
	case contracts.TargetAlamofire:
		return buildSwiftAlamofireExamples(in, sample)
	case contracts.TargetJava:
		return buildJavaApacheExamples(in, sample)
	case contracts.TargetSpring:
		return buildJavaSpringExamples(in, sample)
	default:
		return buildTypeScriptExamples(in, sample)
	}
}

func makeExample(id, filename, title, desc, lang, code string, offline bool) Example {
	return Example{
		ID:              id,
		Path:            "playground/examples/" + filename,
		Filename:        filename,
		Title:           title,
		Description:     desc,
		Language:        lang,
		Code:            strings.TrimRight(code, "\n") + "\n",
		RunnableOffline: offline,
	}
}
