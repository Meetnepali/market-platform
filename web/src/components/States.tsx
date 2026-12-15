import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

/** Centered panel for "nothing here yet" / "couldn't load" moments. */
export function EmptyState({
  icon = 'inbox',
  title,
  children,
  action,
}: {
  icon?: IconName
  title: string
  children?: ReactNode
  action?: ReactNode
}) {
  return (
    <div className="state-panel">
      <span className="state-icon">
        <Icon name={icon} size={22} />
      </span>
      <h3>{title}</h3>
      {children && <p>{children}</p>}
      {action}
    </div>
  )
}

/** One-line status strip: info (blue), error (red), neutral hint. */
export function Banner({
  tone = 'hint',
  icon,
  children,
  action,
}: {
  tone?: 'hint' | 'info' | 'error'
  icon?: IconName
  children: ReactNode
  action?: ReactNode
}) {
  const defaultIcon: IconName = tone === 'error' ? 'alert' : 'info'
  return (
    <div className={`banner banner-${tone}`} role={tone === 'error' ? 'alert' : undefined}>
      <span className="banner-msg">
        <Icon name={icon ?? defaultIcon} size={15} spin={icon === 'loader'} />
        <span>{children}</span>
      </span>
      {action}
    </div>
  )
}
