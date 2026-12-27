import { describe, expect, it, vi } from 'vitest';
import { eventSubscriptions } from '../testing/eventSubscriptions';
import { bindingSources, frontendSources, goSources } from '../testing/sources';

const MODULE = String.raw`bindings\/typhon\/internal\/(\w+)(?:\/(\w+))?`;
const IMPORT = new RegExp(
  String.raw`import\s+(?:type\s+)?(?:\*\s+as\s+(\w+)|\{([^}]*)\})\s+from\s+['"][^'"]*${MODULE}['"]`,
  'g',
);

interface BindingImport {
  file: string;
  pkg: string;
  sub: string;
  namespace: string | null;
  names: Array<{ name: string; alias: string }>;
}

function bindingImports(): BindingImport[] {
  const found: BindingImport[] = [];
  for (const [file, text] of Object.entries(frontendSources)) {
    for (const match of text.matchAll(IMPORT)) {
      const names = (match[2] ?? '')
        .split(',')
        .map((part) => part.trim())
        .filter(Boolean)
        .map((part) => {
          const [name, alias] = part.replace(/^type\s+/, '').split(/\s+as\s+/);
          return { name, alias: alias ?? name };
        });
      found.push({
        file,
        pkg: match[3],
        sub: match[4] ?? '',
        namespace: match[1] ?? null,
        names,
      });
    }
  }
  return found;
}

function modulePath(imp: Pick<BindingImport, 'pkg' | 'sub'>): string {
  return `typhon/internal/${imp.pkg}/${imp.sub || 'index'}.ts`;
}

function exportedNames(source: string): Set<string> {
  const names = new Set<string>();
  for (const match of source.matchAll(/export\s+(?:type\s+)?\{([^}]*)\}/g)) {
    for (const part of match[1].split(',')) {
      const name = part.trim().split(/\s+as\s+/).pop();
      if (name) names.add(name);
    }
  }
  for (const match of source.matchAll(/export\s+(?:declare\s+)?(?:interface|class|enum|const|type|function)\s+(\w+)/g)) {
    names.add(match[1]);
  }
  return names;
}

function serviceModules(pkg: string): Map<string, string> {
  const index = bindingSources[`typhon/internal/${pkg}/index.ts`] ?? '';
  const modules = new Map<string, string>();
  for (const match of index.matchAll(/import\s+\*\s+as\s+(\w+)\s+from\s+"\.\/(\w+)\.js"/g)) {
    modules.set(match[1], `typhon/internal/${pkg}/${match[2]}.ts`);
  }
  return modules;
}

function exportedFunctions(source: string): string[] {
  return [...source.matchAll(/export function (\w+)\(/g)].map((match) => match[1]);
}

interface Use {
  file: string;
  pkg: string;
  type: string;
  method: string;
}

function methodUses(): Use[] {
  const uses: Use[] = [];
  for (const imp of bindingImports()) {
    const text = frontendSources[imp.file];
    const bound: Array<{ alias: string; type: string }> = [];
    if (imp.namespace && imp.sub) {
      bound.push({ alias: imp.namespace, type: imp.sub[0].toUpperCase() + imp.sub.slice(1) });
    }
    if (!imp.sub) {
      const services = serviceModules(imp.pkg);
      for (const { name, alias } of imp.names) {
        if (services.has(name)) bound.push({ alias, type: name });
      }
    }
    for (const { alias, type } of bound) {
      const calls = new RegExp(String.raw`(?<![\w.$])${alias}\.(\w+)`, 'g');
      for (const call of text.matchAll(calls)) {
        uses.push({ file: imp.file, pkg: imp.pkg, type, method: call[1] });
      }
    }
  }
  return uses;
}

function goMethods(pkg: string, type: string): Set<string> {
  const names = new Set<string>();
  const pattern = new RegExp(String.raw`func\s+\(\s*\w+\s+\*?${type}\s*\)\s+([A-Z]\w*)\s*\(`, 'g');
  for (const [path, text] of Object.entries(goSources)) {
    if (!path.startsWith(`internal/${pkg}/`) || path.slice(`internal/${pkg}/`.length).includes('/')) continue;
    for (const match of text.matchAll(pattern)) names.add(match[1]);
  }
  return names;
}

describe('generated bindings', () => {
  const imports = bindingImports();

  it('are present for the tests that rely on them', () => {
    expect(Object.keys(bindingSources).length).toBeGreaterThan(50);
    expect(imports.length).toBeGreaterThan(40);
  });

  it('has a module for every binding the interface imports', () => {
    const missing = imports.filter((imp) => bindingSources[modulePath(imp)] === undefined);
    expect(missing.map((imp) => `${imp.file} -> ${modulePath(imp)}`)).toEqual([]);
  });

  it('exports every name the interface imports from them', () => {
    const missing: string[] = [];
    for (const imp of imports) {
      const source = bindingSources[modulePath(imp)];
      if (source === undefined) continue;
      const exported = exportedNames(source);
      for (const { name } of imp.names) {
        if (!exported.has(name)) missing.push(`${imp.file}: ${name} from ${modulePath(imp)}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it('declares every service method the interface calls', () => {
    const uses = methodUses();
    expect(uses.length).toBeGreaterThan(150);
    const missing: string[] = [];
    for (const use of uses) {
      const file = serviceModules(use.pkg).get(use.type) ?? `typhon/internal/${use.pkg}/${use.type.toLowerCase()}.ts`;
      const source = bindingSources[file];
      if (source === undefined || !exportedFunctions(source).includes(use.method)) {
        missing.push(`${use.file}: ${use.type}.${use.method} in ${use.pkg}`);
      }
    }
    expect([...new Set(missing)]).toEqual([]);
  });

  it('match the Go services they were generated from', () => {
    const stale: string[] = [];
    for (const path of Object.keys(bindingSources)) {
      const match = /^typhon\/internal\/(\w+)\/(service|manager)\.ts$/.exec(path);
      if (!match) continue;
      const type = match[2][0].toUpperCase() + match[2].slice(1);
      const methods = goMethods(match[1], type);
      for (const name of exportedFunctions(bindingSources[path])) {
        if (!methods.has(name)) stale.push(`${path}: ${name}`);
      }
    }
    expect(stale, 'regenerate with: wails3 task common:generate:bindings').toEqual([]);
  });

  it('call methods that exist on the Go side, not only in the generated files', () => {
    const missing: string[] = [];
    for (const use of methodUses()) {
      if (!goMethods(use.pkg, use.type).has(use.method)) {
        missing.push(`${use.file}: ${use.type}.${use.method} in internal/${use.pkg}`);
      }
    }
    expect([...new Set(missing)]).toEqual([]);
  });
});

describe('the pending launch the page takes from Go', () => {
  const TAKER = 'lib/stores/pendingLaunch.ts';
  const STRUCT = 'PendingLaunch';

  // json name → omitempty, as the taker relies on them: an emulator prompt
  // carries no profile, so the profile fields are optional.
  const EXPECTED: Record<string, boolean> = {
    gameId: false,
    platform: false,
    code: false,
    profileId: true,
    profileLaunch: true,
  };

  function goFields(): Record<string, boolean> {
    const body = Object.entries(goSources)
      .filter(([path]) => !path.includes('/'))
      .map(([, text]) => new RegExp(String.raw`type ${STRUCT} struct \{([\s\S]*?)\n\}`).exec(text)?.[1])
      .find((found) => found !== undefined);
    expect(body, `type ${STRUCT} struct in the root Go package`).toBeDefined();
    const fields: Record<string, boolean> = {};
    for (const match of (body ?? '').matchAll(/json:"([^",]+)(,omitempty)?"/g)) fields[match[1]] = match[2] !== undefined;
    return fields;
  }

  it('has every field the taker reads, with the optionality it expects', () => {
    const read = new Set([...frontendSources[TAKER].matchAll(/\b(?:pending|held)\.(\w+)/g)].map((match) => match[1]));
    expect(read.size).toBeGreaterThan(3);
    expect([...read].filter((name) => !(name in EXPECTED))).toEqual([]);
    const go = goFields();
    expect(Object.fromEntries(Object.keys(EXPECTED).map((name) => [name, go[name]]))).toEqual(EXPECTED);
  });

  // The codes it answers with are checked for the whole interface below.
});

describe('error codes the interface names', () => {
  // A code the interface compares against or keys a decision on (a launch hold, an unreachable cloud,
  // the favourites limit) and Go never raises is a branch that never runs, silently. Every quoted code
  // of these domains in an interface source has to be a string in the Go sources; the catalogs are
  // checked by the packages' uicodes tests. Catalog keys are camelCase, so they never match.
  it.each([
    ['cloud', 7],
    ['library', 5],
    ['metadata', 0],
  ])('every quoted %s.* code is raised by Go', (domain, atLeast) => {
    const found = Object.entries(frontendSources).flatMap(([file, text]) =>
      [...text.matchAll(new RegExp(`['"\`](${domain}\\.[a-z_]+)['"\`]`, 'g'))].map((match) => ({ file, code: match[1] })),
    );
    expect(new Set(found.map(({ code }) => code)).size).toBeGreaterThan(atLeast);
    const unknown = found.filter(({ code }) => !Object.values(goSources).some((text) => text.includes(`"${code}"`)));
    expect(unknown.map(({ file, code }) => `${file}: ${code}`)).toEqual([]);
  });
});

describe('runtime events', () => {
  const generated = new Map(
    Object.values(
      import.meta.glob<string>('../../../bindings/events/index.ts', { query: '?raw', import: 'default', eager: true }),
    ).flatMap((text) => [...text.matchAll(/export const (\w+) = "([^"]+)"/g)].map((match) => [match[1], match[2]] as const)),
  );
  const registered = new Set(generated.values());
  const scan = (files: Record<string, string>) => Object.entries(files).flatMap(([file, text]) => eventSubscriptions(file, text, generated));
  const subscriptions = scan(frontendSources);

  it('matches every Go registration, including events with no active listener', () => {
    const names = new Map<string, string>();
    for (const [file, source] of Object.entries(goSources)) {
      const head = file.match(/^internal\/(\w+)\/[^/]+\.go$/);
      if (!head && file.includes('/')) continue;
      const prefix = head ? head[1] + '.' : '';
      for (const [, id, name] of source.matchAll(/^\s*(?:const\s+)?(\w+)\s*=\s*"([\w-]+:[\w-]+)"/gm)) {
        names.set(prefix + id, name);
      }
    }
    const calls = [...goSources['main.go'].matchAll(/application\.RegisterEvent\[.+?\]\(([^)]+)\)/g)];
    const fromGo = calls.map(([, id]) => names.get(id) ?? id);
    expect(fromGo.length).toBeGreaterThan(90);
    expect(fromGo.sort()).toEqual([...registered].sort());
  });

  it('follows generated names through calls, tables and both forms of a loop', () => {
    const source = [
      "import * as AppEvents from '../../../bindings/events';",
      'Events.On(AppEvents.PlaylogRecorded, handler);',
      'export const downloadEvents = { added: AppEvents.DownloadAdded } as const;',
      'const EVENTS = [AppEvents.SourceDegraded] as const;',
      'for (const name of EVENTS) { Events.On(name, handler); }',
      'for (const key of [AppEvents.VerifyStarted, AppEvents.VerifyUpdated]) { on(key, handler); }',
      'Events.On(AppEvents.MissingEvent, handler);',
      "Events.Once('stale:event', handler);",
    ].join('\n');
    const events = scan({ store: source });
    expect(events.filter(({ via }) => via === 'call').map(({ name }) => name)).toEqual(['playlog:recorded', 'AppEvents.MissingEvent', 'stale:event']);
    expect(events.filter(({ via }) => via === 'table').map(({ name }) => name)).toEqual(['download:added']);
    expect(events.filter(({ via }) => via === 'loop').map(({ name }) => name)).toEqual(['source:degraded', 'verify:started', 'verify:updated']);
  });

  it('follows shared event constants through direct and iterated subscriptions', () => {
    const file = [
      "import { AppEvents as E, on } from '../events';",
      'on(E.PlaylogRecorded, handler);',
      'const events = [E.DownloadDegraded] as const;',
      'events.map((name) => on(name, handler));',
      'on(E.DoesNotExist, handler);',
    ].join('\n');
    expect(scan({ file }).map(({ name }) => name)).toEqual(['playlog:recorded', 'download:degraded', 'E.DoesNotExist']);
  });

  it('uses one typed entry point for generated application events', () => {
    const direct = Object.entries(frontendSources).filter(([, source]) => /from\s+['"][^'"]*\/bindings\/events['"]/.test(source));
    expect(direct.map(([path]) => path)).toEqual(['lib/events.ts']);
  });

  it('checks listeners installed when mapping names to disposers', () => {
    const source = [
      "import * as AppEvents from '../../../bindings/events';",
      'const NAMES = [AppEvents.DownloadDegraded] as const;',
      'const offs = NAMES.map((key) => Events.On(key, handler));',
      'NAMES.map((key) => key);',
    ].join('\n');
    expect(scan({ store: source })).toEqual([{ file: 'store', name: 'download:degraded', via: 'loop', generated: true }]);
  });

  it('uses generated names for application event subscriptions', () => {
    expect(subscriptions.filter((event) => !event.generated)).toEqual([]);
    expect(new Set(subscriptions.map((event) => event.name)).size).toBeGreaterThan(85);
  });

  it('are registered in main.go', () => {
    expect(registered.size).toBeGreaterThan(80);
    const loose = subscriptions.filter(({ name }) => !registered.has(name));
    expect(loose.map(({ file, name }) => `${file}: ${name}`)).toEqual([]);
  });

  it('are found where a store keeps them in an array it subscribes to name by name', () => {
    const fromLoops = subscriptions.filter(({ file, via }) => file === 'lib/stores/degraded.ts' && via === 'loop').map(({ name }) => name);
    expect(fromLoops).toContain('download:degraded');
  });

  describe('of the downloads store', () => {
    const STORE = 'lib/stores/downloads.ts';
    // Its own store, lib/stores/network.ts, follows the network change.
    const ELSEWHERE = new Set(['download:network']);

    async function table(): Promise<Record<string, string>> {
      vi.doMock('./backend', () => ({ inWails: false }));
      return { ...(await import('../stores/downloads')).downloadEvents };
    }

    // The kinds the store subscribes to: `listen('added', …)` and `on(downloadEvents.reordered, …)`.
    function subscribedKinds(): Set<string> {
      const text = frontendSources[STORE];
      const kinds = new Set<string>();
      for (const match of text.matchAll(/(?<![\w.])listen\(\s*'(\w+)'/g)) kinds.add(match[1]);
      for (const match of text.matchAll(/(?<![\w.])on\(\s*downloadEvents(?:\.(\w+)|\[\s*'(\w+)'\s*\])/g)) kinds.add(match[1] ?? match[2]);
      return kinds;
    }

    it('subscribes to every event its table names', async () => {
      const events = await table();
      const kinds = subscribedKinds();

      expect(Object.keys(events)).toContain('reordered');
      expect(Object.keys(events).filter((kind) => !kinds.has(kind))).toEqual([]);
    });

    it('names only events main.go registers', async () => {
      expect(Object.values(await table()).filter((name) => !registered.has(name))).toEqual([]);
    });

    it('leaves no registered download event without a subscriber', async () => {
      const events = await table();
      const kinds = subscribedKinds();
      const heard = new Set([
        ...Object.entries(events).filter(([kind]) => kinds.has(kind)).map(([, name]) => name),
        ...subscriptions.filter(({ via }) => via !== 'table').map(({ name }) => name),
      ]);
      const unheard = [...registered].filter((name) => name.startsWith('download:') && !ELSEWHERE.has(name) && !heard.has(name));

      expect([...registered].filter((name) => name.startsWith('download:')).length).toBeGreaterThan(6);
      expect(unheard).toEqual([]);
      expect([...ELSEWHERE].filter((name) => !heard.has(name))).toEqual([]);
    });
  });

  it('are all raised somewhere in the Go sources', () => {
    const events = subscriptions;
    expect(events.length).toBeGreaterThan(40);
    const gone = events.filter(({ name }) => !Object.values(goSources).some((text) => text.includes(`"${name}"`)));
    expect(gone.map(({ file, name }) => `${file}: ${name}`)).toEqual([]);
  });
});
