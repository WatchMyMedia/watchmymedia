import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../../api/client'
import { problemOf } from '../../../api/problems'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { approveJoinRequest, grantJoinRequest, invalidateWorkers, turnAwayJoinRequest, type JoinGrant, type JoinRequest, type Worker } from '../../../api/workers'
import { errorText } from '../../../components/settings/hooks'
import { requestRefusalWords, typedCode, wrongCodeWords } from '../../../lib/workers'

/** A refusal of approving or turning away, in the words for what to do. */
function refusal(error: unknown): string {
  return requestRefusalWords(error instanceof ApiError ? error.status : undefined, errorText(error, ''))
}

/**
 * Approve and Turn away for one request. Approving sends the code typed
 * from the machine, once it has the shape of one, and the server says
 * whether it is the machine's: a wrong one is said under the field, which
 * keeps what was typed. It makes the machine a key, so away from home it
 * asks for the password first. Both read the page again after, whether
 * they worked or the request had gone.
 */
export function useAnswerRequest(r: JoinRequest, done?: { approved?: (w: Worker) => void; granted?: (g: JoinGrant) => void; turnedAway?: () => void }) {
  const qc = useQueryClient()
  // Each refusal of the code is a new one, so the field is focused and it is said again.
  const [codeError, setCodeError] = useState<{ text: string; at: number }>()
  const refuseCode = (text: string | undefined) => setCodeError(text === undefined ? undefined : { text, at: Date.now() + Math.random() })
  const approve = useMutation({
    mutationFn: (code: string) => approveJoinRequest(r.id, code),
    onSuccess: (w) => done?.approved?.(w),
    onError: (e) => {
      if (problemOf(e) === 'wrong-code') refuseCode(wrongCodeWords(r))
    },
    onSettled: () => invalidateWorkers(qc),
  })
  // For the page the machine's own app opened: a grant that app redeems. Nothing changes here until it does.
  const grant = useMutation({
    mutationFn: (code: string) => grantJoinRequest(r.id, code),
    onSuccess: (g) => done?.granted?.(g),
  })
  const turnAway = useMutation({
    mutationFn: () => turnAwayJoinRequest(r.id),
    onSuccess: () => done?.turnedAway?.(),
    onSettled: () => invalidateWorkers(qc),
  })
  /** Approve with what was typed, or say under the field why it isn't the code. */
  const approveWith = (typed: string) => {
    const checked = typedCode(typed, r)
    refuseCode('error' in checked ? checked.error : undefined)
    if (!('error' in checked)) approve.mutate(checked.code)
  }
  const busy = approve.isPending || grant.isPending || turnAway.isPending
  const error = approve.isError && visibleConfirmationError(approve.error) && problemOf(approve.error) !== 'wrong-code' ? refusal(approve.error)
    : grant.isError && visibleConfirmationError(grant.error) ? (problemOf(grant.error) === 'wrong-code' ? wrongCodeWords(r) : refusal(grant.error))
      : turnAway.isError ? refusal(turnAway.error) : undefined
  return { approve, approveWith, grant, codeError: codeError?.text, codeErrorAt: codeError?.at, clearCodeError: () => setCodeError(undefined), turnAway, busy, error }
}
