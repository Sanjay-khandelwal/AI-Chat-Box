import type { UsageSummary } from '../api/usageApi'

interface CreditUsageCardProps {
  summary: UsageSummary
}

export function CreditUsageCard({ summary }: CreditUsageCardProps) {
  const usedPercent =
    summary.allowance > 0
      ? Math.min(100, Math.max(0, (summary.used / summary.allowance) * 100))
      : 0
  const billingCycle = new Date(`${summary.periodStart}T00:00:00Z`).toLocaleDateString(undefined, {
    month: 'short',
    year: 'numeric',
    timeZone: 'UTC',
  })

  return (
    <section className="credit-usage-card" aria-labelledby="credit-usage-heading">
      <header className="credit-usage-header">
        <div>
          <span className="credit-usage-eyebrow">Usage</span>
          <h2 id="credit-usage-heading">Monthly credits</h2>
        </div>
        <span className="credit-cycle-badge">{billingCycle}</span>
      </header>

      <div className="credit-balance">
        <div
          className="credit-balance-ring"
          role="meter"
          aria-label="Credits used"
          aria-valuemin={0}
          aria-valuemax={summary.allowance}
          aria-valuenow={summary.used}
          style={{
            background: `conic-gradient(var(--brand) ${usedPercent}%, #e5ece7 ${usedPercent}% 100%)`,
          }}
        >
          <span>{usedPercent.toFixed(2)}<small>%</small></span>
        </div>
        <div className="credit-balance-copy">
          <strong>{summary.remaining.toFixed(2)}</strong>
          <span>credits remaining</span>
          <p>{summary.used.toFixed(2)} used of {summary.allowance.toFixed(2)}</p>
        </div>
      </div>

      <div className="credit-token-totals" aria-label="Monthly token usage">
        <div>
          <span>Input tokens</span>
          <strong>{summary.inputTokens.toLocaleString()}</strong>
        </div>
        <div>
          <span>Output tokens</span>
          <strong>{summary.outputTokens.toLocaleString()}</strong>
        </div>
      </div>
    </section>
  )
}
