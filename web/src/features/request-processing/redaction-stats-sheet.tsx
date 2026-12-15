import { BarChartIcon, RefreshIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import type { TaskPluginOption } from '@/features/channels/api'
import { getRedactionStats } from '@/features/task-plugins/api'
import { localizedPluginName } from '@/features/task-plugins/lib/plugin-name'
import type { RedactionStats } from '@/features/task-plugins/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatTimestamp } from '@/lib/format'
import { resolveLocalizedText } from '@/lib/localized-text'
import { getServerErrorMessage } from '@/lib/server-error-message'

type StatsProps = { plugin?: TaskPluginOption }

export function RedactionStatsSheet({ plugin }: StatsProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const stats = useQuery({
    queryKey: ['request-plugin-redaction-stats'],
    queryFn: getRedactionStats,
    enabled: open,
    staleTime: 0,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
  })
  let content
  if (stats.isPending) content = <LoadingState />
  else if (stats.isError) {
    content = (
      <ErrorState
        description={getServerErrorMessage(stats.error)}
        onRetry={() => void stats.refetch()}
      />
    )
  } else content = <RedactionSummary stats={stats.data} plugin={plugin} />

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger render={<Button variant='ghost' />}>
        <HugeiconsIcon
          icon={BarChartIcon}
          data-icon='inline-start'
          aria-hidden='true'
        />
        {t('Redaction statistics')}
      </SheetTrigger>
      <SheetContent className='w-full gap-0 sm:max-w-xl'>
        <SheetHeader className='gap-2 border-b'>
          <div className='flex items-center justify-between gap-2 pr-8'>
            <SheetTitle>{t('Redaction statistics')}</SheetTitle>
            <Button
              variant='outline'
              size='sm'
              disabled={stats.isFetching}
              onClick={() => void stats.refetch()}
            >
              {stats.isFetching ? (
                <Spinner data-icon='inline-start' aria-hidden='true' />
              ) : (
                <HugeiconsIcon
                  icon={RefreshIcon}
                  data-icon='inline-start'
                  aria-hidden='true'
                />
              )}
              {t('Refresh')}
            </Button>
          </div>
          <SheetDescription>
            {t(
              'This node counts each redaction instance separately, including dry runs. Totals reset on restart.'
            )}
          </SheetDescription>
        </SheetHeader>
        <div
          className='min-h-0 overflow-y-auto overscroll-contain p-4'
          aria-busy={stats.isFetching}
        >
          {content}
        </div>
      </SheetContent>
    </Sheet>
  )
}

function RedactionSummary({
  stats,
  plugin,
}: StatsProps & { stats: RedactionStats }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const count = (value?: number) => formatNumber(value, locale)
  const duration = (value: number) => t('{{value}} ms', { value: count(value) })
  const metrics = [
    [t('Ingress checks'), count(stats.checks)],
    [t('Blocked by policy'), count(stats.rejected)],
    [t('Failed'), count(stats.failed)],
    [t('Values restored'), count(stats.restored)],
    [t('Average latency'), duration(stats.average_ms)],
    [t('Maximum latency'), duration(stats.max_ms)],
  ]
  const totalSegments = stats.guard_hits + stats.guard_evaluated
  const reuseRate = totalSegments
    ? Intl.NumberFormat(locale, {
        style: 'percent',
        maximumFractionDigits: 1,
      }).format(stats.guard_hits / totalSegments)
    : '—'
  const details = [
    [t('Guard segments evaluated'), count(stats.guard_evaluated)],
    [t('Guard segments reused'), count(stats.guard_hits)],
    [t('Guard reuse rate'), reuseRate],
    [t('Restored from previous turns'), count(stats.history_restored)],
    [t('Images checked'), count(stats.images)],
    [t('Lines covered'), count(stats.covered_lines)],
  ] as const
  const outcomes = {
    continue: t('Passed'),
    reject: t('Blocked by redaction policy'),
    fail: t('Failed'),
  }
  const labels =
    plugin?.configSchema?.properties.actions?.items?.properties?.category
  const categories = stats.categories ?? {}
  const filtered = stats.filtered ?? {}
  const rows = Array.from(
    new Set([...Object.keys(categories), ...Object.keys(filtered)]),
    (key) => ({
      key,
      name:
        resolveLocalizedText(
          labels?.enumTitles?.[labels.enum?.indexOf(key) ?? -1],
          i18n.language
        ) || key,
      matched: categories[key] ?? 0,
      filtered: filtered[key] ?? 0,
    })
  ).sort(
    (left, right) =>
      right.matched - left.matched || right.filtered - left.filtered
  )

  if (stats.checks === 0) {
    return (
      <EmptyState
        title={t('No redaction checks yet')}
        description={
          plugin
            ? t('Try a dry run with {{plugin}}.', {
                plugin: localizedPluginName(plugin, i18n.language),
              })
            : undefined
        }
      />
    )
  }

  return (
    <div className='flex flex-col gap-4 tabular-nums'>
      <p className='text-muted-foreground text-xs'>
        {t('Since {{time}}', { time: formatTimestamp(stats.since) })}
      </p>
      <dl className='bg-muted/50 grid grid-cols-2 gap-4 rounded-xl p-4 sm:grid-cols-3'>
        {metrics.map(([label, value]) => (
          <div
            key={label}
            className='flex min-w-0 flex-col justify-between gap-1'
          >
            <dt className='text-muted-foreground text-xs'>{label}</dt>
            <dd className='text-lg font-semibold tracking-tight wrap-anywhere'>
              {value}
            </dd>
          </div>
        ))}
      </dl>
      <dl className='grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2'>
        {details.map(([label, value]) => (
          <div
            key={label}
            className='flex items-baseline justify-between gap-2'
          >
            <dt className='text-muted-foreground'>{label}</dt>
            <dd className='font-medium'>{value}</dd>
          </div>
        ))}
      </dl>
      {rows.length > 0 ? (
        <div className='flex flex-col gap-2'>
          <Table className='table-fixed'>
            <TableHeader>
              <TableRow>
                <TableHead className='w-2/5'>{t('Category')}</TableHead>
                <TableHead className='text-right whitespace-normal'>
                  {t('Matched')}
                </TableHead>
                <TableHead className='text-right whitespace-normal'>
                  {t('Filtered by context')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody className='[&>tr]:h-10'>
              {rows.map((row) => (
                <TableRow key={row.key}>
                  <TableCell className='wrap-anywhere whitespace-normal'>
                    {row.name}
                  </TableCell>
                  <TableCell className='text-right'>
                    {count(row.matched)}
                  </TableCell>
                  <TableCell className='text-right'>
                    {count(row.filtered)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Context filters skip possible false positives from the model. Explicit rules can still match them.'
            )}
          </p>
        </div>
      ) : (
        <EmptyState className='min-h-32' title={t('No matches found')} />
      )}
      {stats.recent?.length ? (
        <section className='flex flex-col gap-2 border-t pt-4'>
          <h3 className='text-sm font-medium'>
            {t('Recent redaction checks')}
          </h3>
          <Table
            className='table-fixed'
            aria-label={t('Recent redaction checks')}
          >
            <TableHeader>
              <TableRow>
                <TableHead>{t('Time')}</TableHead>
                <TableHead>{t('Result')}</TableHead>
                <TableHead className='text-right whitespace-normal'>
                  {t('Matched')}
                </TableHead>
                <TableHead className='text-right whitespace-normal'>
                  {t('Latency')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {stats.recent.map((check) => (
                <TableRow key={check.sequence}>
                  <TableCell
                    className='text-xs'
                    title={formatTimestamp(check.time)}
                  >
                    {formatTimestamp(check.time).slice(-8)}
                  </TableCell>
                  <TableCell className='wrap-anywhere whitespace-normal'>
                    {outcomes[check.action]}
                  </TableCell>
                  <TableCell className='text-right'>
                    {count(check.matched)}
                  </TableCell>
                  <TableCell className='text-right whitespace-normal'>
                    {duration(check.elapsed_ms)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      ) : null}
    </div>
  )
}
