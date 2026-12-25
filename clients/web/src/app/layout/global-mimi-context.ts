import { api } from '@/lib/api';
import type {
  HubRepository, HubTreeEntry, Issue, Note, Project, PullRequest, Repository, ShelfBook,
} from '@/types/idios';

export type MimiContextSource = {
  id: string;
  label: string;
  summary: string;
  load: () => Promise<string>;
};

const MAX_SOURCE_CONTEXT = 16000;
const slugify = (value: string) => value.normalize('NFKD').toLowerCase()
  .replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');

function boundedJSON(value: unknown, limit = MAX_SOURCE_CONTEXT): string {
  const serialized = JSON.stringify(value, null, 2);
  return serialized.length > limit
    ? serialized.slice(0, limit) + '\n…[context truncated to fit the request budget]'
    : serialized;
}

function source(id: string, label: string, summary: string, load: () => Promise<unknown>): MimiContextSource {
  return { id, label, summary, load: async () => boundedJSON(await load()) };
}

async function shelfBookSource(book: ShelfBook): Promise<MimiContextSource> {
  return source('book:' + book.id, book.title,
    [book.reading_status, book.total_pages ? `page ${book.current_page}/${book.total_pages}` : '', book.tags.join(', ')].filter(Boolean).join(' · ') || 'Shelf book',
    async () => {
      const [readme, annotations, notes, asks] = await Promise.allSettled([
        api.shelfReadme(book.id), api.shelfAnnotations(book.id), api.shelfBookNotes(book.id), api.shelfBookAsks(book.id),
      ]);
      return {
        book,
        readme: readme.status === 'fulfilled' ? readme.value.content : undefined,
        highlights: annotations.status === 'fulfilled' ? annotations.value : [],
        notes: notes.status === 'fulfilled' ? notes.value : [],
        questions: asks.status === 'fulfilled' ? asks.value : [],
        unavailableSources: [
          readme.status === 'rejected' ? 'README' : '',
          annotations.status === 'rejected' ? 'highlights' : '',
          notes.status === 'rejected' ? 'book notes' : '',
          asks.status === 'rejected' ? 'reading questions' : '',
        ].filter(Boolean),
        pdfPageText: 'Not attached. The PDF itself and its page text are not included in this workspace snapshot.',
      };
    });
}

async function localRepositorySource(repository: Repository): Promise<MimiContextSource> {
  return source('repository:' + repository.id, repository.name, repository.description || 'Local IDIOS repository',
    async () => {
      const files = await api.repositoryFileMetadata(repository.id);
      return {
        repository,
        fileCount: files.length,
        paths: files.slice(0, 100).map(({ path, size }) => ({ path, size })),
        omittedFileCount: Math.max(0, files.length - 100),
        note: 'Metadata-only snapshot. File contents are not read until an individual file is selected on the repository page.',
      };
    });
}

async function localRepositoryFileSources(repository: Repository): Promise<MimiContextSource[]> {
  const files = await api.repositoryFileMetadata(repository.id);
  const metadata = source('repository:' + repository.id, repository.name, repository.description || 'Local IDIOS repository', async () => ({
    repository, fileCount: files.length,
    note: 'Metadata only. Select an individual file entry to read its contents.',
  }));
  const fileSources = files.slice(0, 100).map((file) => source(
    'repository-file:' + repository.id + ':' + file.path, file.path,
    'Local file · ' + file.size.toLocaleString() + ' bytes',
    async () => {
      const content = await api.repositoryFile(repository.id, file.path);
      return { repository: repository.name, path: content.path, content: content.content.slice(0, 12000), truncated: content.content.length > 12000 };
    },
  ));
  return [metadata, ...fileSources];
}

async function connectedRepositoryFileSources(repository: HubRepository): Promise<MimiContextSource[]> {
  const branch = repository.default_branch || 'main';
  const metadata = source('hub-repository:' + repository.id, repository.full_path,
    repository.provider + ' · ' + branch + ' · ' + (repository.language || 'connected repository'),
    async () => ({ repository, branch, codeReadAvailable: repository.capabilities.includes('code.read'),
      note: 'Read-only repository metadata. Select an individual file below to attach its contents.' }));
  if (!repository.capabilities.includes('code.read')) return [metadata];
  const entries = new Map<string, HubTreeEntry>();
  const root = await api.hubTree(repository.id, branch, '', '', 1);
  root.items.forEach((item) => entries.set(item.path, item));
  let rootPage = root;
  while (rootPage.has_more && rootPage.page < 3) {
    rootPage = await api.hubTree(repository.id, branch, '', '', rootPage.page + 1);
    rootPage.items.forEach((item) => entries.set(item.path, item));
  }
  const queue = [...entries.values()].filter((item) => item.type === 'tree').map((item) => ({ path: item.path, depth: 1 }));
  let visitedDirectories = 0;
  while (queue.length && visitedDirectories < 24) {
    const batch = queue.splice(0, Math.min(4, 24 - visitedDirectories));
    visitedDirectories += batch.length;
    const results = await Promise.allSettled(batch.map(async (directory) => {
      let page = await api.hubTree(repository.id, branch, directory.path, '', 1);
      const found = [...page.items];
      while (page.has_more && page.page < 2) {
        page = await api.hubTree(repository.id, branch, directory.path, '', page.page + 1);
        found.push(...page.items);
      }
      return { directory, found };
    }));
    for (const result of results) {
      if (result.status !== 'fulfilled') continue;
      for (const item of result.value.found) {
        entries.set(item.path, item);
        if (item.type === 'tree' && result.value.directory.depth < 3 && queue.length + visitedDirectories < 48) {
          queue.push({ path: item.path, depth: result.value.directory.depth + 1 });
        }
      }
    }
  }
  const fileSources = [...entries.values()]
    .filter((item) => item.type === 'blob' && item.size >= 0 && item.size <= 96000)
    .sort((a, b) => a.path.localeCompare(b.path))
    .slice(0, 120)
    .map((item) => source('hub-file:' + repository.id + ':' + item.path, item.path,
      repository.full_path + ' · ' + item.size + ' bytes', async () => {
        const file = await api.hubFile(repository.id, item.path, branch);
        if (file.encoding === 'base64') return { repository: repository.full_path, path: item.path, unavailable: 'Binary/base64 content is omitted.' };
        return { repository: repository.full_path, branch, path: file.path, content: file.content.slice(0, 12000), truncated: file.content.length > 12000 };
      }));
  return [metadata, ...fileSources];
}
async function connectedRepositorySource(repository: HubRepository): Promise<MimiContextSource> {
  return source('hub-repository:' + repository.id, repository.full_path,
    [repository.provider, repository.default_branch || 'default branch unknown', repository.language, repository.visibility].filter(Boolean).join(' · '),
    async () => {
      const branch = repository.default_branch || 'main';
      if (!repository.capabilities.includes('code.read')) {
        return {
          repository: {
            id: repository.id, full_path: repository.full_path, provider: repository.provider,
            visibility: repository.visibility, language: repository.language, default_branch: branch,
          },
          note: 'This provider connection does not grant code.read access. No repository files were read.',
        };
      }
      const firstPage = await api.hubTree(repository.id, branch, '', '', 1);
      const tree = [...firstPage.items];
      let page = firstPage;
      while (page.has_more && page.page < 4) {
        page = await api.hubTree(repository.id, branch, '', '', page.page + 1);
        tree.push(...page.items);
      }
      return {
        repository: {
          id: repository.id, full_path: repository.full_path, provider: repository.provider,
          visibility: repository.visibility, language: repository.language, default_branch: branch,
        },
        branch,
        tree: tree.map(({ path, type, size }) => ({ path, type, size })),
        hasMoreTreeEntries: page.has_more,
        note: 'Metadata-only provider snapshot. File contents are never fetched from the repository overview; open the repository and explicitly select individual files to attach their contents.',
      };
    });
}

export async function listMimiContextSources(pathname: string): Promise<MimiContextSource[]> {
  const path = pathname.split('?')[0];
  const parts = path.split('/').filter(Boolean).map((part) => {
    try { return decodeURIComponent(part); } catch { return part; }
  });

  if (parts[0] === 'shelf' && parts[1] === 'asks') {
    const asks = await api.shelfAsks('all');
    return asks.slice(0, 80).map((ask) => source('shelf-ask:' + ask.id, ask.book_title + ' · ' + ask.question,
      [ask.status, ask.reason].filter(Boolean).join(' · ') || 'Reading question', async () => ask));
  }
  if (parts[0] === 'shelf' && parts[1] === 'graph') {
    const graph = await api.shelfGraph();
    return [source('shelf-graph:all', 'Shelf knowledge graph', graph.nodes.length + ' nodes · ' + graph.edges.length + ' relationships', async () => graph)];
  }

  if (parts[0] === 'shelf') {
    const shelf = await api.shelf();
    const books = shelf.books.filter((book) => book.available);
    const requestedBook = parts[1] && !['asks', 'graph'].includes(parts[1])
      ? books.find((book) => book.id === parts[1] || slugify(book.title) === parts[1].toLowerCase())
      : undefined;
    if (requestedBook) return [await shelfBookSource(requestedBook)];
    return books.slice(0, 60).map((book) => ({
      id: 'book:' + book.id,
      label: book.title,
      summary: [book.reading_status, book.tags.join(', ')].filter(Boolean).join(' · ') || 'Shelf book',
      load: async () => {
        const detailed = await api.shelfBook(book.id);
        const item = await shelfBookSource(detailed);
        return item.load();
      },
    }));
  }

  if (parts[0] === 'repositories') {
    if (parts[1] === 'remote' && parts[2]) {
      const repositories = await api.hubRepositories();
      const repository = repositories.find((item) => item.id === parts[2]);
      return repository ? await connectedRepositoryFileSources(repository) : [];
    }
    const dashboard = await api.dashboard();
    const local = dashboard.repositories;
    const remote = await api.hubRepositories().catch(() => []);
    const requested = parts[1] ? local.find((item) => item.id === parts[1] || slugify(item.name) === parts[1].toLowerCase()) : undefined;
    if (requested) return await localRepositoryFileSources(requested);
    return [
      ...await Promise.all(local.slice(0, 50).map(localRepositorySource)),
      ...await Promise.all(remote.slice(0, 50).map(connectedRepositorySource)),
    ];
  }

  if (parts[0] === 'issues') {
    const issues = await api.issues();
    return issues.slice(0, 80).map((item: Issue) => source(
      'issue:' + item.id,
      `${item.repository_name || 'Repository'}#${item.number} · ${item.title}`,
      [item.status, item.priority, item.type].filter(Boolean).join(' · '),
      async () => item,
    ));
  }

  if (parts[0] === 'pull-requests') {
    const requests = await api.pullRequests();
    return requests.slice(0, 80).map((item: PullRequest) => source(
      'pull-request:' + item.id,
      `${item.repository_name || 'Repository'}! ${item.number} · ${item.title}`,
      [item.status, item.is_draft ? 'draft' : 'ready'].join(' · '),
      async () => item,
    ));
  }

  if (parts[0] === 'projects') {
    const projects = await api.projects();
    const requested = parts[1] ? projects.find((item) => item.id === parts[1] || slugify(item.name) === parts[1].toLowerCase()) : undefined;
    const selected = requested ? [requested] : projects.slice(0, 60);
    return selected.map((item: Project) => source('project:' + item.id, item.name, item.description || 'IDIOS project', async () => {
      const [issues, repositories] = await Promise.allSettled([
        api.projectIssues(item.id), api.projectRepositories(item.id),
      ]);
      return {
        project: item,
        issues: issues.status === 'fulfilled' ? issues.value : [],
        repositories: repositories.status === 'fulfilled' ? repositories.value : [],
      };
    }));
  }

  if (parts[0] === 'notes') {
    const notes = await api.notes();
    return notes.slice(0, 80).map((item: Note) => source(
      'note:' + item.id,
      item.title || 'Untitled note',
      item.content.slice(0, 150).replace(/\s+/g, ' '),
      async () => item,
    ));
  }

  if (parts[0] === 'graph') {
    const graph = await api.graph();
    return [source('knowledge-graph:all', 'Knowledge graph', `${graph.nodes.length} nodes · ${graph.edges.length} relationships`, async () => graph)];
  }

  const dashboard = await api.dashboard();
  return [source('workspace:overview', 'Workspace overview',
    `${dashboard.repositories.length} repositories · ${dashboard.issues.length} issues · ${dashboard.projects.length} projects · ${dashboard.notes.length} notes`,
    async () => ({
      profile: dashboard.profile,
      metrics: dashboard.metrics,
      repositories: dashboard.repositories,
      issues: dashboard.issues.slice(0, 40),
      projects: dashboard.projects,
      notes: dashboard.notes.slice(0, 40).map(({ id, title, labels, updated_at }) => ({ id, title, labels, updated_at })),
    }))];
}


export type MimiWorkspaceContextInventory = {
  sources: MimiContextSource[];
  unavailableScopes: string[];
};

// Build a bounded, read-only catalogue across the workspace. Each source is still
// loaded only after the user selects it in the picker; this does not preload contents.
export async function listMimiWorkspaceContextSources(): Promise<MimiWorkspaceContextInventory> {
  const scopes: Array<{ path: string; label: string }> = [
    { path: '/shelf', label: 'Shelf' },
    { path: '/repositories', label: 'Repositories' },
    { path: '/issues', label: 'Issues' },
    { path: '/pull-requests', label: 'Pull requests' },
    { path: '/projects', label: 'Projects' },
    { path: '/notes', label: 'Notes' },
    { path: '/graph', label: 'Knowledge graph' },
  ];
  const results = await Promise.allSettled(scopes.map((scope) => listMimiContextSources(scope.path)));
  const sources = new Map<string, MimiContextSource>();
  const unavailableScopes: string[] = [];
  const maxWorkspaceSources = 500;
  const maxSourcesPerScope = Math.ceil(maxWorkspaceSources / scopes.length);

  results.forEach((result, index) => {
    if (result.status === 'rejected') {
      unavailableScopes.push(scopes[index].label);
      return;
    }
    // Reserve a fair share for each scope before merging the catalogue. This
    // bounds both per-scope iteration and the total inventory for large workspaces.
    for (const item of result.value.slice(0, maxSourcesPerScope)) {
      if (sources.size >= maxWorkspaceSources) break;
      if (!sources.has(item.id)) sources.set(item.id, item);
    }
  });

  return { sources: [...sources.values()], unavailableScopes };
}
