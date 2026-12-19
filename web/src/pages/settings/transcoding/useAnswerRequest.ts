import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../../api/client'
import { problemOf } from '../../../api/problems'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { approveJoinRequest, invalidateWorkers, turnAwayJoinRequest, type JoinRequest, type Worker } from '../../../api/workers'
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
export function useAnswerRequest(r: JoinRequest, done?: { approved?: (w: Worker) => void; turnedAway?: () => void }) {
  const qc = useQueryClient()
  const [codeError, setCodeError] = useState<string>()
  const approve = useMutation({
    mutationFn: (code: string) => approveJoinRequest(r.id, code),
    onSuccess: (w) => done?.approved?.(w),
    onError: (e) => {
      if (problemOf(e) === 'wrong-code') setCodeError(wrongCodeWords(r))
    },
    onSettled: () => invalidateWorkers(qc),
  })
  const turnAway = useMutation({
    mutationFn: () => turnAwayJoinRequest(r.id),
    onSuccess: () => done?.turnedAway?.(),
    onSettled: () => invalidateWorkers(qc),
  })
  /** Approve with what was typed, or say under the field why it isn't the code. */
  const approveWith = (typed: string) => {
    const checked = typedCode(typed, r)
    setCodeError('error' in checked ? checked.error : undefined)
    if (!('error' in checked)) approve.mutate(checked.code)
  }
  const busy = approve.isPending || turnAway.isPending
  const error = approve.isError && visibleConfirmationError(approve.error) && problemOf(approve.error) !== 'wrong-code' ? refusal(approve.error) : turnAway.isError ? refusal(turnAway.error) : undefined
  return { approve, approveWith, codeError, clearCodeError: () => setCodeError(undefined), turnAway, busy, error }
}
