// Where a card's count of episodes left sits, apart from Card.tsx so that file exports only components.

/**
 * The count's classes: beside the pointer's More, which takes the top right
 * of the card under the pointer, `--more` moves it to More's left while
 * More shows (kit.css).
 */
export function countClass(more: boolean): string {
  return `tv-card__count${more ? ' tv-card__count--more' : ''}`
}
