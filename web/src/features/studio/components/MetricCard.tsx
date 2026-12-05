
import { Icon, type IconName } from './Icon'

interface MetricCardProps {
  label: string
  value: string | number
  icon: IconName
  description?: string
}

export function MetricCard({
  label,
  value,
  icon,
  description,
}: MetricCardProps) {
  return (
    <article className="fs-metric-card">
      <div className="fs-metric-top">
        <span className="fs-metric-label">{label}</span>
        <Icon name={icon} size={19} />
      </div>

      <div className="fs-metric-value">{value}</div>

      {description && (
        <p className="fs-metric-description">
          {description}
        </p>
      )}
    </article>
  )
}
