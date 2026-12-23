import { useDeleteHistory } from '../../api/activity'
import { Dialog } from '../Dialog'

/** Asks before viewings leave History, and says what goes with them and what stays. */
export function DeleteViewings({ groups, onDone, onClose }: { groups: readonly number[]; onDone: () => void; onClose: () => void }) {
  const remove = useDeleteHistory()
  return (
    <Dialog title={groups.length === 1 ? 'Delete this viewing from History?' : `Delete ${groups.length} viewings from History?`} onClose={onClose} width="max-w-[30rem]">
      <div className="space-y-4 px-6 pb-6 pt-4">
        <p className="text-[15px] leading-relaxed text-neutral-200">
          {groups.length === 1 ? 'It leaves History, Stats and the person’s totals. Where they left off stays as it is.' : 'They leave History, Stats and each person’s totals. Where people left off stays as it is.'}
        </p>
        {remove.isError && (
          <p role="alert" className="text-sm text-red-400">
            {remove.error.message}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" onClick={onClose} className="btn">
            Cancel
          </button>
          <button type="button" disabled={remove.isPending} onClick={() => remove.mutate([...groups], { onSuccess: onDone })} className="btn btn-primary">
            Delete
          </button>
        </div>
      </div>
    </Dialog>
  )
}
