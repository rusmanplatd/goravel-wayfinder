import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, it } from 'node:test';

import {
    buildCommandString,
    matchesAnyPattern,
    wayfinder,
} from '../dist/index.js';

describe('buildCommandString', () => {
    it('returns default command with no options', () => {
        assert.equal(
            buildCommandString(),
            'go run . artisan wayfinder:generate',
        );
    });

    it('appends path, skip, form, http, and docs flags when configured', () => {
        assert.equal(
            buildCommandString({
                path: 'resources/inertia',
                routes: false,
                actions: false,
                types: false,
                formVariants: true,
                httpClient: true,
                docs: true,
            }),
            'go run . artisan wayfinder:generate --path=resources/inertia --skip-routes --skip-actions --skip-types --with-form --with-http --with-docs',
        );
    });

    it('supports a custom command', () => {
        assert.equal(
            buildCommandString({
                command: './artisan wayfinder:generate',
                formVariants: true,
            }),
            './artisan wayfinder:generate --with-form',
        );
    });
});

describe('matchesAnyPattern', () => {
    const root = '/workspace/app';
    const patterns = ['routes/**/*.go', 'app/http/controllers/**/*.go'];

    it('matches nested route and controller go files', () => {
        assert.equal(
            matchesAnyPattern('/workspace/app/routes/web.go', root, patterns),
            true,
        );
        assert.equal(
            matchesAnyPattern(
                '/workspace/app/app/http/controllers/admin/post_controller.go',
                root,
                patterns,
            ),
            true,
        );
    });

    it('ignores non-matching files and files outside root', () => {
        assert.equal(
            matchesAnyPattern('/workspace/app/resources/js/app.ts', root, patterns),
            false,
        );
        assert.equal(
            matchesAnyPattern('/other/routes/web.go', root, patterns),
            false,
        );
    });
});

describe('wayfinder plugin lifecycle', () => {
    it('runs command on buildStart and on matching watcher events', async () => {
        const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wf-vite-test-'));
        const markerFile = path.join(tmpDir, 'runs.txt');

        const plugin = wayfinder({
            command: `node -e "require('fs').appendFileSync('${markerFile.replace(/\\/g, '\\\\')}', 'run\\n')"`,
            debounce: 20,
        });

        plugin.configResolved?.({ root: tmpDir });
        await plugin.buildStart?.();

        const listeners = new Map();
        plugin.configureServer?.({
            config: { root: tmpDir },
            watcher: {
                on(event, listener) {
                    listeners.set(event, listener);
                },
            },
        });

        // Non-matching file should not trigger.
        listeners.get('change')(path.join(tmpDir, 'README.md'));
        // Matching file should trigger once (debounced).
        listeners.get('change')(path.join(tmpDir, 'routes/web.go'));
        listeners.get('change')(path.join(tmpDir, 'routes/api.go'));

        await new Promise((resolve) => setTimeout(resolve, 200));

        const runs = fs
            .readFileSync(markerFile, 'utf8')
            .trim()
            .split('\n')
            .filter(Boolean);

        assert.equal(runs.length, 2);
        fs.rmSync(tmpDir, { recursive: true, force: true });
    });
});
