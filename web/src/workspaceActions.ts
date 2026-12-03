export interface MutationResult {
  workspaceId: string
  relativePath: string
  pathKey: string | null
  revision: string
  indexState: string
}
export interface TrashItem {
  entryId: string
  relativePath: string
  revision: string
  sizeBytes: number
  deletedAt: string
  restorePending?: boolean
}
export interface GitView {
  available: boolean
  reason?: string
  branch?: string
  unborn?: boolean
  entries?: { relativePath: string; originalRelativePath?: string; status: string }[]
  commits?: { id: string; subject: string; author: string; timestamp: string }[]
  nextOffset?: number
}

export const unavailableGit: Record<string, string> = {
  workspace_unavailable: 'The registered workspace folder is unavailable.',
  git_missing: 'No trusted Git installation was found.',
  not_worktree_root: 'This workspace is a subdirectory of a Git worktree. Register the worktree root to view Git status and history.',
  not_repository: 'The workspace root does not contain a Git repository.',
  git_metadata_external: 'Git metadata could not be verified inside the workspace.',
  git_linked_worktree: 'Git is unavailable for linked worktrees.',
  git_external_objects: 'The Git object store could not be verified inside the workspace.',
  unsupported_repository_layout: 'The repository layout or configuration cannot be verified for read-only use.',
  git_timeout: 'The Git command exceeded its five-second limit.',
  git_command_failed: 'Git could not read this repository.',
  git_output_invalid: 'Git returned a record whose workspace scope could not be verified.',
}
