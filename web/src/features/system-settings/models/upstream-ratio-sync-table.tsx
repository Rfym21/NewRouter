/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { Search } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  DataTableView,
  MobileCardList,
  useDataTable,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { LoadingState } from '@/components/loading-state'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import type { PricingCurrency } from '@/features/model-pricing/currency'
import { useDebounce } from '@/hooks/use-debounce'
import { useMediaQuery } from '@/hooks/use-media-query'

import type {
  DifferencesMap,
  PricingSyncModels,
  PricingSyncValues,
} from '../types'
import type {
  PriceAdjustment,
  AdjustedSyncPrice,
} from './upstream-price-adjustment'
import { SyncSourceHeader } from './upstream-price-cells'
import { useUpstreamRatioSyncColumns } from './upstream-ratio-sync-columns'
import {
  getSyncPriceKind,
  getSyncSourceChoices,
  matchLocalSyncPrices,
  sameSyncPrice,
  syncPriceSelection,
  SyncPriceContext,
  type PricingMatchMode,
  type PricingSourceSelection,
  type PricingSourceSelections,
} from './upstream-ratio-sync-helpers'

export type PricingSyncRow = {
  model: string
  prices: PricingSyncModels[string]
  differences: DifferencesMap[string]
  sourceConfidence?: Record<string, boolean>
}
type UpstreamRatioSyncTableProps = {
  prices: PricingSyncModels
  localModels: Record<string, PricingSyncValues>
  adjustments?: Record<string, PriceAdjustment>
  adjustedPrices?: Record<string, AdjustedSyncPrice>
  currency?: PricingCurrency | null
  onAdjustPrices?: (models: string[], mode: PriceAdjustment) => void
  toolbar?: ReactNode
  differences: DifferencesMap
  selectedSources: PricingSourceSelections
  isDisabled: boolean
  isSyncing: boolean
  onSelectPrices: (selections: PricingSourceSelection[]) => void
  onUnselectPrices: (models: string[]) => void
}
export function UpstreamRatioSyncTable(props: UpstreamRatioSyncTableProps) {
  const { t } = useTranslation()
  const isMobile = useMediaQuery('(max-width: 640px)')
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const [search, setSearch] = useState('')
  const [priceStatus, setPriceStatus] = useState<'all' | 'unset' | 'different'>(
    'different'
  )
  const [kind, setKind] = useState('__all__')
  const [matchMode, setMatchMode] = useState<PricingMatchMode>('exact')
  const showUnchanged = priceStatus === 'all'
  const debouncedSearch = useDebounce(search, 250)
  const matchedPrices = useMemo(
    () =>
      priceStatus === 'all'
        ? props.prices
        : matchLocalSyncPrices(props.prices, props.localModels, matchMode),
    [props.prices, props.localModels, matchMode, priceStatus]
  )
  const rows = useMemo(
    () =>
      Object.entries(matchedPrices)
        .filter(
          ([, values]) =>
            priceStatus === 'all' ||
            (priceStatus === 'unset' &&
              getSyncPriceKind(values.current) === 'unset') ||
            (priceStatus === 'different' &&
              Object.values(values.upstreams).some(
                (candidate) => !sameSyncPrice(values.current, candidate)
              ))
        )
        .map(([model, prices]) => ({
          model,
          prices,
          differences: props.differences[model],
          sourceConfidence: Object.fromEntries(
            Object.entries(prices.source_models ?? {}).map(([key, matched]) => [
              key,
              Object.values(props.differences[matched.model] ?? {}).every(
                (difference) =>
                  difference?.confidence?.[matched.source] !== false
              ),
            ])
          ),
        }))
        .sort((a, b) => a.model.localeCompare(b.model)),
    [matchedPrices, props.differences, priceStatus]
  )
  const filteredRows = useMemo(
    () =>
      rows.filter(
        (row) =>
          row.model
            .toLowerCase()
            .includes(debouncedSearch.trim().toLowerCase()) &&
          (kind === '__all__' ||
            Object.values(row.prices.upstreams).some(
              (price) => getSyncPriceKind(price) === kind
            ))
      ),
    [rows, debouncedSearch, kind]
  )
  const sourceNames = useMemo(
    () =>
      [
        ...new Set(
          Object.values(props.prices).flatMap((row) =>
            Object.keys(row.upstreams)
          )
        ),
      ].sort(),
    [props.prices]
  )
  const hiddenSelectionCount = useMemo(() => {
    const visibleModels = new Set(filteredRows.map((row) => row.model))
    return Object.keys(props.selectedSources).filter(
      (model) => !visibleModels.has(model)
    ).length
  }, [filteredRows, props.selectedSources])
  const bulkStates = useMemo(
    () =>
      Object.fromEntries(
        sourceNames.map((source) => {
          const selections = filteredRows.flatMap((row) => {
            const choices = getSyncSourceChoices(row.prices, source)
            if (choices.length !== 1) return []
            const key = choices[0]
            if (
              !showUnchanged &&
              sameSyncPrice(row.prices.current, row.prices.upstreams[key]) &&
              props.selectedSources[row.model] !== key
            ) {
              return []
            }
            return [syncPriceSelection(row.model, row.prices, key)]
          })
          return [
            source,
            {
              selections,
              selectedModels: selections
                .filter(
                  (selection) =>
                    props.selectedSources[selection.model] === source
                )
                .map((selection) => selection.model),
            },
          ]
        })
      ),
    [filteredRows, sourceNames, props.selectedSources, showUnchanged]
  )
  const columns = useUpstreamRatioSyncColumns(sourceNames, isMobile)
  const { table } = useDataTable({
    data: filteredRows,
    columns,
    getRowId: (row) => row.model,
    pagination,
    onPaginationChange: setPagination,
    autoResetPageIndex: false,
    ensurePageInRange: (pageCount) => {
      const lastPage = Math.max(0, pageCount - 1)
      if (pagination.pageIndex > lastPage) {
        setPagination((prev) => ({ ...prev, pageIndex: lastPage }))
      }
    },
    withFilteredRowModel: false,
    withSortedRowModel: true,
    withFacetedRowModel: false,
  })
  const types = [
    { value: '__all__', label: t('All Types') },
    { value: 'expression', label: t('Expression pricing') },
    { value: 'token', label: t('Per-token') },
    { value: 'request', label: t('Per-request') },
  ]
  const priceStatuses = [
    { value: 'all', label: t('All models') },
    { value: 'unset', label: t('Only show models with unset prices') },
    { value: 'different', label: t('Only show models with different prices') },
  ]
  const matchingModes = [
    { value: 'exact', label: t('Exact match') },
    { value: 'fuzzy', label: t('Fuzzy match') },
  ]
  let content: ReactNode
  if (props.isSyncing) {
    content = <LoadingState message={t('Fetching upstream prices...')} />
  } else if (rows.length === 0) {
    content = (
      <EmptyState
        title={
          priceStatus === 'different'
            ? t('No upstream price differences found')
            : t('No results found')
        }
        bordered
        className='min-h-48 flex-1'
      />
    )
  } else if (isMobile) {
    content = (
      <>
        <div className='shrink-0 space-y-2 rounded-md border px-3 py-2'>
          {sourceNames.map((source) => (
            <SyncSourceHeader key={source} source={source} />
          ))}
        </div>
        <div className='min-h-0 flex-1 overflow-y-auto'>
          <MobileCardList table={table} emptyTitle={t('No results found')} />
        </div>
      </>
    )
  } else {
    content = (
      <DataTableView
        table={table}
        containerClassName='min-h-0 flex-1 rounded-md'
        tableContainerClassName='h-full min-h-0'
        tableHeaderClassName='[background-color:var(--table-header)]'
        tableBodyClassName='[&>tr]:h-14'
        splitHeaderScrollClassName='h-full'
        bodyContainerClassName='[scrollbar-gutter:stable]'
        splitHeader
        getColumnClassName={(_, part) =>
          part === 'header'
            ? 'h-11 px-3 align-middle'
            : 'h-14 px-3 py-2 align-middle'
        }
        getRowClassName={() => 'align-middle'}
        emptyContent={t('No results found')}
        emptyCellClassName='h-24 text-center'
      />
    )
  }
  return (
    <SyncPriceContext.Provider
      value={{
        bulkStates,
        selectedSources: props.selectedSources,
        adjustments: props.adjustments ?? {},
        adjustedPrices: props.adjustedPrices ?? {},
        currency: props.currency ?? null,
        onAdjustPrices: props.onAdjustPrices,
        showUnchanged,
        isDisabled: props.isDisabled,
        onSelectPrices: props.onSelectPrices,
        onUnselectPrices: props.onUnselectPrices,
      }}
    >
      <div className='flex h-full min-h-0 flex-col gap-3'>
        <div className='flex shrink-0 flex-wrap items-center gap-2'>
          {props.toolbar}
          <div className='relative min-w-40 flex-1 sm:max-w-72'>
            <Search
              className='text-muted-foreground absolute top-1/2 left-2 size-4 -translate-y-1/2'
              aria-hidden
            />
            <Input
              value={search}
              onChange={(event) => {
                setSearch(event.target.value)
                table.setPageIndex(0)
              }}
              placeholder={t('Search model name...')}
              aria-label={t('Search models')}
              className='ps-8'
              disabled={props.isDisabled}
            />
          </div>
          <Select
            value={kind}
            items={types}
            onValueChange={(value) => {
              if (value) {
                setKind(value)
                table.setPageIndex(0)
              }
            }}
            disabled={props.isDisabled}
          >
            <SelectTrigger className='w-36' aria-label={t('Billing Mode')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {types.map((type) => (
                  <SelectItem value={type.value} key={type.value}>
                    {type.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Select
            value={priceStatus}
            items={priceStatuses}
            onValueChange={(value) => {
              if (
                value === 'all' ||
                value === 'unset' ||
                value === 'different'
              ) {
                setPriceStatus(value)
                table.setPageIndex(0)
              }
            }}
            disabled={props.isDisabled}
          >
            <SelectTrigger
              className='w-full sm:w-64'
              aria-label={t('Price status')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {priceStatuses.map((status) => (
                  <SelectItem value={status.value} key={status.value}>
                    {status.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Select
            value={matchMode}
            items={matchingModes}
            onValueChange={(value) => {
              if (value === 'exact' || value === 'fuzzy') {
                setMatchMode(value)
                table.setPageIndex(0)
              }
            }}
            disabled={props.isDisabled || priceStatus === 'all'}
          >
            <SelectTrigger
              className='w-40'
              aria-label={t('Local model matching')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {matchingModes.map((mode) => (
                  <SelectItem value={mode.value} key={mode.value}>
                    {mode.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <span className='text-muted-foreground text-xs sm:ml-auto'>
            USD / {t('1M token')}
          </span>
        </div>
        {priceStatus !== 'all' && (
          <p className='text-muted-foreground text-xs'>
            {matchMode === 'exact'
              ? t('Price filters use local models with the same name.')
              : t(
                  'Price filters use local models. Fuzzy matching ignores case and matches names containing one another; exact names take priority. Review each upstream offer before syncing.'
                )}
          </p>
        )}
        {content}
        <div className='shrink-0 space-y-2'>
          {hiddenSelectionCount > 0 && (
            <p className='text-muted-foreground text-xs' role='status'>
              {t('Selected models hidden by filters: {{count}}', {
                count: hiddenSelectionCount,
              })}
            </p>
          )}
          <DataTablePagination table={table} />
        </div>
      </div>
    </SyncPriceContext.Provider>
  )
}
