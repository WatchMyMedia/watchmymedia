import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../../api/client'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { approveJoinRequest, invalidateWorkers, turnAwayJoinRequest, type JoinRequest, type Worker } from '../../../api/workers'
import { errorText } from '../../../components/settings/hooks'
import { requestRefusalWords } from '../../../lib/workers'

/** A refusal of approving or turning away, in the words for what to do. */
function refusal(error: unknown): string {
  return requestRefusalWords(error instanceof ApiError ? error.status : undefined, errorText(error, ''))
}

/**
 * Approve and Turn away for one request. Approving makes the machine a key,
 * so away from home it asks for the password first; both read the page
 * again after, whether they worked or the request had gone.
 */
export function useAnswerRequest(r: JoinRequest, done?: { approved?: (w: Worker) => void; turnedAway?: () => void }) {
  const qc = useQueryClient()
  const approve = useMutation({
    mutationFn: () => approveJoinRequest(r.id),
    onSuccess: (w) => done?.approved?.(w),
    onSettled: () => invalidateWorkers(qc),
  })
  const turnAway = useMutation({
    mutationFn: () => turnAwayJoinRequest(r.id),
    onSuccess: () => done?.turnedAway?.(),
    onSettled: () => invalidateWorkers(qc),
  })
  const busy = approve.isPending || turnAway.isPending
  const error = approve.isError && visibleConfirmationError(approve.error) ? refusal(approve.error) : turnAway.isError ? refusal(turnAway.error) : undefined
  return { approve, turnAway, busy, error }
}
