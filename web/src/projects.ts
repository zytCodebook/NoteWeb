import { api } from './editorSession'

export interface Binding { workspaceId: string; directory: string | null }
export interface Shortcut { relativePath: string; valid: boolean }
export interface Project {
  projectId: string; name: string; description: string; phase: string
  binding: Binding | null; shortcuts: Record<string, Shortcut>; revision: number
}
export interface RuleSource { markdown: string; revision: number }
export interface Rules { globalRules: RuleSource; projectRules?: RuleSource }
export interface RulePreview {
  markdown: string; suggestedPath: string | null
  referencedDocuments: { title: string; relativePath: string; target: string }[]
}
export const projectsPath = (id: string) => '/api/projects/' + encodeURIComponent(id)
export const getProject = (id: string, signal?: AbortSignal) => api<Project>(projectsPath(id), { signal })
export function projectDocument(project: Project, path?: string) {
  return { name: 'knowledge', params: { workspaceId: project.binding?.workspaceId },
    query: { projectId: project.projectId, ...(path ? { note: path } : {}) } }
}
export const shortcutLabels: Record<string, string> = {
  readme: 'README', prd: 'PRD', architecture: 'Architecture', adrs: 'ADRs', agents: 'AGENTS.md',
  roadmap: 'Roadmap', tasks: 'Tasks', tests: 'Tests', acceptance: 'Acceptance evidence',
}
