import { useEffect, useState } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useCatalogue } from './catalogue'

type Summary = Schemas['WorkflowSummary']
type Node = Schemas['Node']

/** Lower case and no accent, so that "mail recu" finds "Mail reçu". */
export const plain = (text: string) =>
  text.normalize('NFD').replaceAll(/[̀-ͯ]/g, '').toLowerCase()

export type StatusFilter = 'all' | 'enabled' | 'disabled'

export const matches = (
  workflow: Summary,
  query: string,
  status: StatusFilter,
  details: Record<string, string>,
) => {
  if (status === 'enabled' && !workflow.enabled) return false
  if (status === 'disabled' && workflow.enabled) return false
  const words = plain(query).split(/\s+/).filter(Boolean)
  const text = plain(`${workflow.name} ${details[workflow.id] ?? ''}`)
  return words.every((word) => text.includes(word))
}

/**
 * What a workflow does, in the words of the page: the service and the text of
 * its action and of each reaction. The list does not carry it, so each workflow
 * is read once, and only when the user searches.
 */
export function useWorkflowTexts(
  apiBaseUrl: string,
  token: string,
  workflows: Summary[],
  wanted: boolean,
) {
  const { capability } = useCatalogue()
  const [nodes, setNodes] = useState<Record<string, Node[]>>({})

  useEffect(() => {
    if (!wanted) return
    const controller = new AbortController()
    const client = createApiClient(apiBaseUrl)
    for (const { id } of workflows) {
      if (nodes[id]) continue
      void toResult(
        client.GET('/workflows/{workflow_id}', {
          params: { path: { workflow_id: id } },
          headers: { Authorization: `Bearer ${token}` },
          signal: controller.signal,
        }),
      ).then((result) => {
        if (!result.ok) return
        const { trigger, reactions, condition } = result.data
        setNodes((known) => ({
          ...known,
          [id]: [trigger, ...reactions, ...(condition?.then ?? []), ...(condition?.else ?? [])],
        }))
      })
    }
    return () => controller.abort()
    // `nodes` only says what is already known: a new answer must not restart the reading.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [apiBaseUrl, token, workflows, wanted])

  const texts: Record<string, string> = {}
  for (const [id, list] of Object.entries(nodes)) {
    texts[id] = list
      .map((node) => {
        const label = capability(node.service_id, { id: node.capability_id } as Schemas['Capability'])
        return `${node.service_id} ${label} ${node.capability_id}`
      })
      .join(' ')
  }
  return { texts, ready: workflows.every(({ id }) => nodes[id]) }
}
