package target

import (
	"fmt"
	"strings"
)

// RenderGradlePublishExtras returns the Gradle Kotlin DSL snippet that bundles
// README.md, index.html, and wayfinder-runtime/ under META-INF/wayfinder/ in the JAR
// and configures the maven-publish publication and optional custom Maven repository.
func RenderGradlePublishExtras(opts TargetOptions, defaultArtifactID, defaultDesc string) string {
	artifactID := strings.TrimSpace(opts.PackageName)
	if artifactID == "" {
		artifactID = defaultArtifactID
	}
	desc := strings.TrimSpace(opts.PackageDescription)
	if desc == "" {
		desc = defaultDesc
	}
	license := strings.TrimSpace(opts.PackageLicense)
	author := strings.TrimSpace(opts.PackageAuthor)
	repo := strings.TrimSpace(opts.PackageRepository)
	homepage := strings.TrimSpace(opts.PackageHomepage)
	registry := strings.TrimSpace(opts.Publish.Registry)
	userEnv := strings.TrimSpace(opts.Publish.UsernameEnv)
	passEnv := strings.TrimSpace(opts.Publish.PasswordEnv)
	if passEnv == "" {
		passEnv = strings.TrimSpace(opts.Publish.TokenEnv)
	}

	var b strings.Builder
	b.WriteString(`
tasks.named<Jar>("jar") {
    from(projectDir) {
        include("README.md", "index.html", "wayfinder-runtime/**")
        into("META-INF/wayfinder")
    }
}

publishing {
    publications {
        create<MavenPublication>("maven") {
            artifactId = ` + fmt.Sprintf("%q", artifactID) + `
            from(components["java"])
            pom {
                name.set(` + fmt.Sprintf("%q", artifactID) + `)
                description.set(` + fmt.Sprintf("%q", desc) + `)`)

	if homepage != "" {
		b.WriteString("\n                url.set(" + fmt.Sprintf("%q", homepage) + ")")
	}
	if license != "" {
		b.WriteString(fmt.Sprintf(`
                licenses {
                    license {
                        name.set(%q)
                    }
                }`, license))
	}
	if author != "" {
		b.WriteString(fmt.Sprintf(`
                developers {
                    developer {
                        name.set(%q)
                    }
                }`, author))
	}
	if repo != "" {
		b.WriteString(fmt.Sprintf(`
                scm {
                    url.set(%q)
                }`, repo))
	}

	b.WriteString(`
            }
        }
    }
    repositories {
        val registryUrl = System.getenv("WAYFINDER_MAVEN_REGISTRY") ?: ` + fmt.Sprintf("%q", registry) + `
        if (registryUrl.isNotBlank()) {
            maven {
                name = "custom"
                url = uri(registryUrl)`)

	uExpr := `System.getenv("WAYFINDER_MAVEN_USERNAME") ?: System.getenv("MAVEN_USERNAME")`
	if userEnv != "" {
		uExpr = fmt.Sprintf(`System.getenv("WAYFINDER_MAVEN_USERNAME") ?: System.getenv(%q)`, userEnv)
	}
	pExpr := `System.getenv("WAYFINDER_MAVEN_PASSWORD") ?: System.getenv("MAVEN_PASSWORD")`
	if passEnv != "" {
		pExpr = fmt.Sprintf(`System.getenv("WAYFINDER_MAVEN_PASSWORD") ?: System.getenv(%q)`, passEnv)
	}
	b.WriteString(fmt.Sprintf(`
                val mavenUser = %s ?: ""
                val mavenPass = %s ?: ""
                if (mavenUser.isNotBlank() || mavenPass.isNotBlank()) {
                    credentials {
                        username = mavenUser
                        password = mavenPass
                    }
                }`, uExpr, pExpr))

	b.WriteString(`
            }
        }
    }
}
`)
	return b.String()
}
