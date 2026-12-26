import {
  Area,
  AreaChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { useLocale } from '../../shared/i18n'
import type { AgentChartPoint } from './lib/agent-metrics-series'

export function AgentMetricsChart({ data }: { data: AgentChartPoint[] }) {
  const { t } = useLocale()
  return (
    <ResponsiveContainer width="100%" height="100%" minHeight={240}>
      <AreaChart data={data} margin={{ top: 12, right: 12, left: 4, bottom: 8 }}>
        <defs>
          <linearGradient id="ovCpuFill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--chart-1)" stopOpacity={0.35} />
            <stop offset="100%" stopColor="var(--chart-1)" stopOpacity={0} />
          </linearGradient>
          <linearGradient id="ovMemFill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--chart-4)" stopOpacity={0.2} />
            <stop offset="100%" stopColor="var(--chart-4)" stopOpacity={0} />
          </linearGradient>
        </defs>
        <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
        <XAxis
          dataKey="h"
          stroke="var(--muted-foreground)"
          fontSize={11}
          tickLine={false}
          axisLine={false}
          interval="preserveStartEnd"
          minTickGap={28}
        />
        <YAxis
          yAxisId="cpu"
          domain={[0, 100]}
          ticks={[0, 25, 50, 75, 100]}
          stroke="var(--muted-foreground)"
          fontSize={11}
          tickLine={false}
          axisLine={false}
          width={44}
          tickFormatter={(value: number) => `${value}%`}
        />
        <YAxis
          yAxisId="mem"
          orientation="right"
          domain={[0, (dataMax: number) => Math.max(1, Math.ceil(Number(dataMax) || 0))]}
          stroke="var(--muted-foreground)"
          fontSize={11}
          tickLine={false}
          axisLine={false}
          width={48}
          tickFormatter={(value: number) => `${value} GB`}
        />
        <Tooltip
          contentStyle={{
            background: 'var(--card)',
            border: '1px solid var(--border)',
            borderRadius: 8,
            fontSize: 12,
          }}
          formatter={(value, name) => {
            const n = typeof value === 'number' ? value : Number(value)
            if (!Number.isFinite(n)) return ['—', String(name)]
            if (name === t('overview.chart.cpuPct')) return [`${n}%`, String(name)]
            return [`${n} GB`, String(name)]
          }}
        />
        <Legend
          verticalAlign="bottom"
          height={28}
          wrapperStyle={{ fontSize: 12, color: 'var(--muted-foreground)' }}
        />
        <Area
          yAxisId="cpu"
          type="monotone"
          dataKey="cpu"
          name={t('overview.chart.cpuPct')}
          stroke="var(--chart-1)"
          strokeWidth={2}
          fill="url(#ovCpuFill)"
          connectNulls
          dot={{ r: 3, strokeWidth: 0, fill: 'var(--chart-1)' }}
          activeDot={{ r: 5 }}
          isAnimationActive={false}
        />
        <Area
          yAxisId="mem"
          type="monotone"
          dataKey="memFreeGb"
          name={t('overview.chart.freeRamGb')}
          stroke="var(--chart-4)"
          strokeWidth={2}
          fill="url(#ovMemFill)"
          connectNulls
          dot={{ r: 3, strokeWidth: 0, fill: 'var(--chart-4)' }}
          activeDot={{ r: 5 }}
          isAnimationActive={false}
        />
      </AreaChart>
    </ResponsiveContainer>
  )
}
