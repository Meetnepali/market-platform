import type { ReactNode } from 'react'
import { EmptyState } from './States'
import type { IconName } from './Icon'

export interface Column<T> {
  key: string
  header: ReactNode
  align?: 'left' | 'right' | 'center'
  width?: string
  /** Label shown beside the value when the table collapses to cards on phones. */
  label?: string
  /** Phones: 'hide' drops the column, 'full' spans the whole card row. */
  mobile?: 'hide' | 'full'
  render: (row: T) => ReactNode
}

interface DataTableProps<T> {
  columns: Column<T>[]
  rows: T[]
  rowKey: (row: T) => string
  onRowClick?: (row: T) => void
  rowClassName?: (row: T) => string | undefined
  emptyTitle?: string
  emptyMessage?: string
  emptyIcon?: IconName
  /** Show skeleton rows instead of the empty state while data is on its way. */
  loading?: boolean
  /** Caps the scrollable body height so long lists never grow the page.
   *  Pass `false` to let a short table (e.g. 10 rows) size naturally. */
  maxHeight?: string | false
  className?: string
}

const alignClass = (c: Column<unknown>) =>
  [
    c.align === 'right' ? 'text-right' : c.align === 'center' ? 'text-center' : '',
    c.mobile === 'hide' ? 'm-hide' : c.mobile === 'full' ? 'm-full' : '',
  ]
    .filter(Boolean)
    .join(' ') || undefined

/**
 * The one table used everywhere in the app: sticky header, its own
 * internal vertical scroll (bounded by maxHeight) so a 300+ row
 * watchlist never forces the whole page to scroll. On phones every
 * table except `.chain` folds into a stack of cards.
 */
export function DataTable<T>({
  columns,
  rows,
  rowKey,
  onRowClick,
  rowClassName,
  emptyTitle = 'Nothing to show yet',
  emptyMessage,
  emptyIcon,
  loading,
  maxHeight = '60vh',
  className,
}: DataTableProps<T>) {
  if (!loading && rows.length === 0) {
    return (
      <EmptyState icon={emptyIcon} title={emptyTitle}>
        {emptyMessage}
      </EmptyState>
    )
  }

  const cls = ['table-wrapper', className, loading ? 'is-loading' : ''].filter(Boolean).join(' ')

  return (
    <div className={cls} style={maxHeight ? { maxHeight, overflowY: 'auto' } : undefined}>
      <table>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.key} className={alignClass(c as Column<unknown>)} style={c.width ? { width: c.width } : undefined}>
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {loading
            ? Array.from({ length: 10 }, (_, r) => (
                <tr key={r} className="skeleton-row" aria-hidden>
                  {columns.map((c, i) => (
                    <td key={c.key} className={alignClass(c as Column<unknown>)}>
                      <span className="skeleton-bar" style={{ width: `${44 + ((r * 7 + i * 3) % 5) * 10}%` }} />
                    </td>
                  ))}
                </tr>
              ))
            : rows.map((row) => (
                <tr
                  key={rowKey(row)}
                  className={[onRowClick ? 'clickable' : '', rowClassName?.(row) ?? ''].filter(Boolean).join(' ') || undefined}
                  onClick={onRowClick ? () => onRowClick(row) : undefined}
                >
                  {columns.map((c) => (
                    <td
                      key={c.key}
                      className={alignClass(c as Column<unknown>)}
                      data-label={c.label ?? (typeof c.header === 'string' ? c.header : undefined)}
                    >
                      {c.render(row)}
                    </td>
                  ))}
                </tr>
              ))}
        </tbody>
      </table>
    </div>
  )
}
