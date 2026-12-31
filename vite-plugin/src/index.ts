import { spawn } from 'node:child_process';
import path from 'node:path';

export interface WayfinderOptions {
    /**
     * Base output directory passed to `--path`.
     * Defaults to the value configured in `config/wayfinder.go` (`resources/js`).
     */
    path?: string;

    /**
     * Command used to invoke the Goravel Wayfinder generator.
     * @default "go run . artisan wayfinder:generate"
     */
    command?: string;

    /**
     * Whether to generate named route helpers.
     * @default true
     */
    routes?: boolean;

    /**
     * Whether to generate controller action helpers.
     * @default true
     */
    actions?: boolean;

    /**
     * Whether to generate TypeScript types for models, HTTP requests, and responses.
     * @default true
     */
    types?: boolean;

    /**
     * Whether to generate HTML form helper variants (`.form`).
     * @default false
     */
    formVariants?: boolean;

    /**
     * Whether to generate fetch-based HTTP client helpers (`.fetch`).
     * @default false
     */
    httpClient?: boolean;

    /**
     * Whether to generate the interactive HTML file explorer (`<target-path>/index.html`).
     * @default true
     */
    docs?: boolean;

    /**
     * File glob patterns watched during Vite dev server mode.
     * @default ["routes/**\/*.go", "app/http/**\/*.go", "app/models/**\/*.go", "modules/**\/*.go"]
     */
    patterns?: string[];

    /**
     * Debounce interval in milliseconds for file watch regeneration.
     * @default 150
     */
    debounce?: number;
}

export interface ViteServerLike {
    config?: {
        root?: string;
    };
    watcher: {
        on(event: string, listener: (filePath: string) => void): void;
    };
}

export interface VitePluginLike {
    name: string;
    configResolved?(config: { root: string }): void;
    buildStart?(): Promise<void> | void;
    configureServer?(server: ViteServerLike): void;
}

const DEFAULT_COMMAND = 'go run . artisan wayfinder:generate';
const DEFAULT_PATTERNS = [
    'routes/**/*.go',
    'app/http/**/*.go',
    'app/models/**/*.go',
    'modules/**/*.go',
];
const DEFAULT_DEBOUNCE_MS = 150;

/**
 * Builds the full CLI command string with flags derived from WayfinderOptions.
 */
export function buildCommandString(options: WayfinderOptions = {}): string {
    const base = (options.command ?? DEFAULT_COMMAND).trim();
    const flags: string[] = [];

    if (options.path) {
        flags.push(`--path=${options.path}`);
    }
    if (options.routes === false) {
        flags.push('--skip-routes');
    }
    if (options.actions === false) {
        flags.push('--skip-actions');
    }
    if (options.types === false) {
        flags.push('--skip-types');
    }
    if (options.formVariants === true) {
        flags.push('--with-form');
    }
    if (options.httpClient === true) {
        flags.push('--with-http');
    }
    if (options.docs === true) {
        flags.push('--with-docs');
    }

    return flags.length > 0 ? `${base} ${flags.join(' ')}` : base;
}

/**
 * Converts a simple glob pattern (supporting `**`, `*`, `?`) into a RegExp.
 */
export function globToRegExp(pattern: string): RegExp {
    const normalized = pattern.replace(/\\/g, '/').replace(/^\.\//, '');
    let regex = '^';

    for (let i = 0; i < normalized.length; i++) {
        const ch = normalized[i];
        if (ch === '*') {
            if (normalized[i + 1] === '*') {
                if (normalized[i + 2] === '/') {
                    regex += '(?:.*/)?';
                    i += 2;
                } else {
                    regex += '.*';
                    i += 1;
                }
            } else {
                regex += '[^/]*';
            }
        } else if (ch === '?') {
            regex += '[^/]';
        } else if ('.+^${}()|[]\\'.includes(ch)) {
            regex += '\\' + ch;
        } else {
            regex += ch;
        }
    }

    regex += '$';
    return new RegExp(regex);
}

/**
 * Reports whether `filePath` (relative to `root`) matches any of the given glob `patterns`.
 */
export function matchesAnyPattern(
    filePath: string,
    root: string,
    patterns: string[],
): boolean {
    const rel = path.relative(root, filePath).replace(/\\/g, '/');
    if (rel.startsWith('..')) {
        return false;
    }
    return patterns.some((pattern) => globToRegExp(pattern).test(rel));
}

function runCommand(command: string, cwd: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const child = spawn(command, {
            cwd,
            shell: true,
            stdio: 'inherit',
        });

        child.on('error', (err) => reject(err));
        child.on('close', (code) => {
            if (code === 0) {
                resolve();
            } else {
                reject(new Error(`wayfinder command exited with code ${code}: ${command}`));
            }
        });
    });
}

/**
 * Vite plugin that runs `wayfinder:generate` on build/dev start and watches
 * Goravel route and controller files for automatic regeneration.
 */
export function wayfinder(options: WayfinderOptions = {}): VitePluginLike {
    const command = buildCommandString(options);
    const patterns = options.patterns ?? DEFAULT_PATTERNS;
    const debounceMs = options.debounce ?? DEFAULT_DEBOUNCE_MS;

    let projectRoot = process.cwd();
    let running = false;
    let rerunQueued = false;
    let debounceTimer: ReturnType<typeof setTimeout> | undefined;

    const executeGenerate = async (): Promise<void> => {
        if (running) {
            rerunQueued = true;
            return;
        }

        running = true;
        try {
            await runCommand(command, projectRoot);
        } catch (err) {
            const message = err instanceof Error ? err.message : String(err);
            console.error(`[goravel-wayfinder] ${message}`);
        } finally {
            running = false;
            if (rerunQueued) {
                rerunQueued = false;
                void executeGenerate();
            }
        }
    };

    const scheduleGenerate = (): void => {
        if (debounceTimer) {
            clearTimeout(debounceTimer);
        }
        debounceTimer = setTimeout(() => {
            debounceTimer = undefined;
            void executeGenerate();
        }, debounceMs);
    };

    return {
        name: 'goravel-wayfinder',

        configResolved(config) {
            if (config.root) {
                projectRoot = config.root;
            }
        },

        async buildStart() {
            await executeGenerate();
        },

        configureServer(server) {
            if (server.config?.root) {
                projectRoot = server.config.root;
            }

            const onFileEvent = (filePath: string) => {
                if (matchesAnyPattern(filePath, projectRoot, patterns)) {
                    scheduleGenerate();
                }
            };

            server.watcher.on('add', onFileEvent);
            server.watcher.on('change', onFileEvent);
            server.watcher.on('unlink', onFileEvent);
        },
    };
}

export default wayfinder;
