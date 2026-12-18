/** The classes that lay out a machine's row: its words take the width, its load drops under them on phones. */
export const machineRow = {
  row: 'flex flex-wrap items-center gap-x-3.5 gap-y-2 px-5 py-3.5 sm:flex-nowrap',
  words: 'min-w-0 flex-1 basis-[calc(100%-3.375rem)] sm:basis-auto',
  load: 'ml-[3.375rem] flex-1 sm:ml-0 sm:w-36 sm:flex-none',
}
