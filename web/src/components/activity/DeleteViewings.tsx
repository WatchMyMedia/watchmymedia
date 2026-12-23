import { useDeleteHistory } from '../../api/activity'
import { AskFirst } from './AskFirst'
import { askedText } from './styles'

/** Asks before viewings leave History, and says what goes with them and what stays. */
export function DeleteViewings({ groups, onDone, onClose }: { groups: readonly number[]; onDone: () => void; onClose: () => void }) {
  const remove = useDeleteHistory()
  const one = groups.length === 1
  return (
    <AskFirst title={one ? 'Delete this viewing from History?' : `Delete ${groups.length} viewings from History?`} confirm="Delete" act={() => remove.mutateAsync([...groups])} onDone={onDone} onClose={onClose}>
      <p className={askedText}>{one ? 'It leaves History, Stats and the person’s totals. Where they left off stays as it is.' : 'They leave History, Stats and each person’s totals. Where people left off stays as it is.'}</p>
    </AskFirst>
  )
}
