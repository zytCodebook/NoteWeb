export interface ReadingPosition {
  headingId: string
  scrollOffset: number
  headingOffset: number
}

export interface RecentDocument {
  workspaceId: string
  workspaceName: string
  projectId?: string
  projectName?: string
  relativePath: string
  available: boolean
  position: ReadingPosition
}

export async function getRecents(): Promise<{ lastOpened: RecentDocument | null; recents: RecentDocument[] }> {
  const response = await fetch('/api/recents', { cache: 'no-store' })
  if (!response.ok) throw new Error('Cannot load recent documents')
  return response.json()
}

export function resumeRoute(item: RecentDocument) {
  return { name: 'knowledge', params: { workspaceId: item.workspaceId }, query: { note: item.relativePath, resume: '1', projectId:item.projectId } }
}
