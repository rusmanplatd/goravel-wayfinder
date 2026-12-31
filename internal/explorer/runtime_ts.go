package explorer

import (
	"path/filepath"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

const runtimeDirName = "wayfinder-runtime"
const runtimeMarkerFile = ".wayfinder-runtime"

func writeTSOfflineRuntime(outputPath string) ([]string, error) {
	runtimeDir := filepath.Join(outputPath, runtimeDirName)
	markerPath := filepath.Join(runtimeDir, runtimeMarkerFile)
	if err := target.WriteFileWithDirs(markerPath, "goravel-wayfinder-runtime\n"); err != nil {
		return nil, err
	}

	transpilerPath := filepath.Join(runtimeDir, "ts-offline.js")
	if err := target.WriteFileWithDirs(transpilerPath, tsOfflineTranspilerJS); err != nil {
		return nil, err
	}
	return []string{transpilerPath}, nil
}

// tsOfflineTranspilerJS is a zero-dependency browser-safe TypeScript type-stripper
// and ESM-to-CommonJS transformer used as an offline fallback when Monaco CDN is unavailable.
const tsOfflineTranspilerJS = `(function (global) {
  "use strict";

  function stripBalancedBlock(src, openIdx) {
    var depth = 0;
    var i = openIdx;
    var inStr = null;
    while (i < src.length) {
      var ch = src[i];
      if (inStr) {
        if (ch === "\\" && i + 1 < src.length) { i += 2; continue; }
        if (ch === inStr) inStr = null;
        i++;
        continue;
      }
      if (ch === "'" || ch === '"' || ch === "\x60") { inStr = ch; i++; continue; }
      if (ch === "{") depth++;
      else if (ch === "}") {
        depth--;
        if (depth === 0) return i + 1;
      }
      i++;
    }
    return src.length;
  }

  function removeTypeBlocks(src) {
    var out = "";
    var i = 0;
    var re = /(?:^|\n)[ \t]*(?:export[ \t]+)?(?:declare[ \t]+)?interface[ \t]+[A-Za-z_$][A-Za-z0-9_$]*[^{]*\{/g;
    var m;
    while ((m = re.exec(src)) !== null) {
      out += src.slice(i, m.index);
      var openIdx = m.index + m[0].length - 1;
      i = stripBalancedBlock(src, openIdx);
      re.lastIndex = i;
    }
    out += src.slice(i);
    return out;
  }

  function transpileTSOffline(source) {
    var code = String(source || "").replace(/\r\n/g, "\n");

    // Remove interface blocks and single-line type/declare aliases.
    code = removeTypeBlocks(code);
    code = code.replace(/^[ \t]*(?:export[ \t]+)?(?:declare[ \t]+)?type[ \t]+[A-Za-z_$][A-Za-z0-9_$]*(?:<[^>]*>)?[ \t]*=[\s\S]*?(?:;|\n(?=[ \t]*(?:export|import|const|let|var|function|class|async|\/\/|\/\*|$)))/gm, "\n");
    code = code.replace(/^[ \t]*import[ \t]+type[ \t]+[^;\n]+;?[ \t]*$/gm, "");
    code = code.replace(/^[ \t]*export[ \t]+type[ \t]+[^;\n]+;?[ \t]*$/gm, "");

    // Rewrite ES imports to CommonJS require().
    code = code.replace(/^[ \t]*import[ \t]+\*[ \t]+as[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, 'const $1 = require("$2");');
    code = code.replace(/^[ \t]*import[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)[ \t]*,[ \t]*\{([^}]+)\}[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, function (_, defName, named, mod) {
      var cleanNamed = named.replace(/\btype\s+/g, "").replace(/\bas\b/g, ":");
      return 'const __m_' + defName + ' = require("' + mod + '"); const ' + defName + ' = __m_' + defName + '.default || __m_' + defName + '; const {' + cleanNamed + '} = __m_' + defName + ';';
    });
    code = code.replace(/^[ \t]*import[ \t]+\{([^}]+)\}[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, function (_, named, mod) {
      var cleanNamed = named.replace(/\btype\s+/g, "").replace(/\bas\b/g, ":");
      return 'const {' + cleanNamed + '} = require("' + mod + '");';
    });
    code = code.replace(/^[ \t]*import[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, 'const __m_$1 = require("$2"); const $1 = __m_$1.default || __m_$1;');
    code = code.replace(/^[ \t]*import[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, 'require("$1");');

    // Rewrite ES exports to CommonJS exports.
    code = code.replace(/^[ \t]*export[ \t]+default[ \t]+/gm, "exports.default = ");
    code = code.replace(/^[ \t]*export[ \t]+(const|let|var)[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)(?:[ \t]*:[ \t]*[^=\n;]+)?[ \t]*=/gm, "$1 $2 = exports.$2 =");
    code = code.replace(/^[ \t]*export[ \t]+(async[ \t]+)?function[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)/gm, "$1function $2");
    code = code.replace(/^[ \t]*export[ \t]+class[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)/gm, "class $1");
    code = code.replace(/^[ \t]*export[ \t]+\{([^}]+)\}[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, function (_, names, mod) {
      var parts = names.split(",").map(function (p) { return p.trim(); }).filter(Boolean);
      var out = ['const __re = require("' + mod + '");'];
      parts.forEach(function (p) {
        if (p.indexOf("type ") === 0) return;
        var m = p.split(/\s+as\s+/);
        var srcName = m[0].trim();
        var dstName = (m[1] || m[0]).trim();
        out.push("exports." + dstName + " = __re." + srcName + ";");
      });
      return out.join(" ");
    });
    code = code.replace(/^[ \t]*export[ \t]+\{([^}]+)\}[ \t]*;?/gm, function (_, names) {
      return names.split(",").map(function (p) {
        p = p.trim();
        if (!p || p.indexOf("type ") === 0) return "";
        var m = p.split(/\s+as\s+/);
        return "exports." + (m[1] || m[0]).trim() + " = " + m[0].trim() + ";";
      }).join(" ");
    });
    code = code.replace(/^[ \t]*export[ \t]+\*[ \t]+from[ \t]+['"]([^'"]+)['"][ \t]*;?/gm, 'Object.assign(exports, require("$1"));');

    // Strip common inline TS type annotations (const x: Type = ..., as const / as Type, return types).
    code = code.replace(/\b(const|let|var)[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)[ \t]*:[ \t]*[A-Za-z0-9_$<>\[\]|&.\s?]+(?=[ \t]*=)/g, "$1 $2");
    code = code.replace(/\s+as\s+(?:const|[A-Za-z_$][A-Za-z0-9_$.<>\[\]|&\s]*)(?=[;,\)\]\}\n])/g, "");
    code = code.replace(/(\b(?:async[ \t]+)?function[ \t]+[A-Za-z_$][A-Za-z0-9_$]*)[ \t]*<[^>\n]+>(?=[ \t]*\()/g, "$1");
    code = code.replace(/(\([^)\n]*\))[ \t]*:[ \t]*[A-Za-z0-9_$<>\[\]|&.\s?]+(?=[ \t]*\{)/g, "$1");

    // Re-attach top-level exported functions/classes if they were declared with export.
    var origExportFn = /^[ \t]*export[ \t]+(?:async[ \t]+)?(?:function|class)[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)/gm;
    var ef;
    var trailing = [];
    while ((ef = origExportFn.exec(String(source || ""))) !== null) {
      trailing.push("exports." + ef[1] + " = " + ef[1] + ";");
    }
    if (trailing.length > 0) {
      code += "\n" + trailing.join("\n") + "\n";
    }

    return code;
  }

  global.__WAYFINDER_TS_TRANSPILE__ = transpileTSOffline;
})(typeof window !== "undefined" ? window : globalThis);
`
