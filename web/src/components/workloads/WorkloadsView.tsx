import { useEffect, useMemo, useState } from 'react'
import { AlertCircle, FileCode2, Gauge, Minus, Plus, RotateCw, ScrollText, Search, Terminal, Trash2 } from 'lucide-react'
import type { HPASummary, InspectedResource, PodSummary, WorkloadSummary } from '../../types/k8s'
import { api, formatAge, formatCores, formatMemoryMiB } from '../../lib/api'
import { buildHpaYaml } from '../../lib/templates'
import { KindBadge, StatusBadge } from '../shared/StatusBadge'

interface WorkloadsViewProps {
  mode: 'workloads' | 'pods'
  workloads: WorkloadSummary[]
  pods: PodSummary[]
  hpas?: HPASummary[]
  metricsAvailable?: boolean
  kindFilter?: string
  onKindFilterChange?: (k: string) => void
  onCreateManifest?: (yaml: string) => void
  dark: boolean
  canWrite?: boolean
  onInspect: (res: InspectedResource) => void
  onChanged: (msg: string) => void
}

function parsePctNumber(v?: string): number | null {
  if (!v || !v.endsWith('%')) return null
  const num = Number(v.slice(0, -1))
  return Number.isFinite(num) ? num : null
}

export function WorkloadsView({
  mode,
  workloads,
  pods,
  hpas = [],
  metricsAvailable = true,
  kindFilter: controlledKind,
  onKindFilterChange,
  onCreateManifest,
  dark,
  canWrite = true,
  onInspect,
  onChanged,
}: WorkloadsViewProps) {
  const [search, setSearch] = useState('')
  const [internalKindFilter, setInternalKindFilter] = useState('all')
  const [onlyIssues, setOnlyIssues] = useState(false)
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [deleteConfirmKey, setDeleteConfirmKey] = useState<string | null>(null)

  // Quick HPA builder state
  const [createHpaOpen, setCreateHpaOpen] = useState(false)
  const [hpaTargetKey, setHpaTargetKey] = useState('')
  const [hpaName, setHpaName] = useState('')
  const [hpaNameTouched, setHpaNameTouched] = useState(false)
  const [hpaMin, setHpaMin] = useState('2')
  const [hpaMax, setHpaMax] = useState('8')
  const [hpaCpu, setHpaCpu] = useState('70')
  const [hpaMem, setHpaMem] = useState('')
  const [hpaErr, setHpaErr] = useState('')
  const [hpaBusy, setHpaBusy] = useState(false)

  const kindFilter = controlledKind ?? internalKindFilter
  const setKindFilter = (next: string) => {
    setInternalKindFilter(next)
    onKindFilterChange?.(next)
  }

  const scalableWorkloads = useMemo(
    () => workloads.filter((w) => w.kind === 'Deployment' || w.kind === 'StatefulSet'),
    [workloads],
  )

  const hpaByTarget = useMemo(() => {
    const map = new Map<string, HPASummary>()
    for (const h of hpas) {
      map.set(`${h.namespace}/${h.targetKind.toLowerCase()}/${h.targetName}`, h)
    }
    return map
  }, [hpas])

  useEffect(() => {
    if (scalableWorkloads.length === 0) return
    const exists = scalableWorkloads.some((w) => `${w.namespace}/${w.kind}/${w.name}` === hpaTargetKey)
    if (!exists) {
      const preferred =
        scalableWorkloads.find((w) => !hpaByTarget.has(`${w.namespace}/${w.kind.toLowerCase()}/${w.name}`)) ||
        scalableWorkloads[0]
      setHpaTargetKey(`${preferred.namespace}/${preferred.kind}/${preferred.name}`)
      if (!hpaNameTouched) {
        setHpaName(`${preferred.name}-hpa`)
      }
    }
  }, [scalableWorkloads, hpaTargetKey, hpaByTarget, hpaNameTouched])

  const filteredWorkloads = useMemo(() => {
    const q = search.trim().toLowerCase()
    return workloads.filter((w) => {
      if (kindFilter !== 'all' && w.kind !== kindFilter) return false
      if (onlyIssues && ['Ready', 'Active', 'Complete'].includes(w.status)) return false
      if (!q) return true
      return (
        w.name.toLowerCase().includes(q) ||
        w.namespace.toLowerCase().includes(q) ||
        w.images.some((i) => i.toLowerCase().includes(q))
      )
    })
  }, [workloads, search, kindFilter, onlyIssues])

  const filteredPods = useMemo(() => {
    const q = search.trim().toLowerCase()
    return pods.filter((p) => {
      if (onlyIssues && ['Running', 'Succeeded'].includes(p.statusReason)) return false
      if (!q) return true
      return (
        p.name.toLowerCase().includes(q) ||
        p.namespace.toLowerCase().includes(q) ||
        p.nodeName.toLowerCase().includes(q) ||
        p.statusReason.toLowerCase().includes(q)
      )
    })
  }, [pods, search, onlyIssues])

  const filteredHPAs = useMemo(() => {
    const q = search.trim().toLowerCase()
    return hpas.filter((h) => {
      if (onlyIssues && h.status === 'Active') return false
      if (!q) return true
      return (
        h.name.toLowerCase().includes(q) ||
        h.namespace.toLowerCase().includes(q) ||
        h.targetName.toLowerCase().includes(q) ||
        h.targetKind.toLowerCase().includes(q) ||
        h.metrics.some((m) => m.name.toLowerCase().includes(q))
      )
    })
  }, [hpas, search, onlyIssues])

  const cardCls = `rounded-2xl border overflow-hidden ${
    dark ? 'bg-[#0b1120]/85 border-slate-800/80' : 'bg-white/95 border-slate-200 shadow-sm'
  }`
  const inputCls = dark
    ? 'bg-[#080d1a] border-slate-700 text-slate-100 placeholder:text-slate-500'
    : 'bg-white border-slate-300 text-slate-900 placeholder:text-slate-400'

  const buildDraftYaml = (): { yaml: string; err?: string } => {
    const [ns, kind, targetName] = hpaTargetKey.split('/')
    const cleanName = hpaName.trim()
    const min = Number(hpaMin)
    const max = Number(hpaMax)
    const cpu = hpaCpu.trim() ? Number(hpaCpu) : null
    const mem = hpaMem.trim() ? Number(hpaMem) : null

    if (!ns || !kind || !targetName) return { yaml: '', err: 'Select a target Deployment or StatefulSet.' }
    if (!cleanName || !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(cleanName)) {
      return { yaml: '', err: 'HPA name must be lowercase alphanumeric/hyphens.' }
    }
    if (!Number.isInteger(min) || min < 0 || !Number.isInteger(max) || max < 1 || max < min) {
      return { yaml: '', err: 'Max replicas must be >= 1 and >= Min replicas.' }
    }
    if ((cpu === null || cpu <= 0) && (mem === null || mem <= 0)) {
      return { yaml: '', err: 'Specify at least one CPU or Memory target percentage (> 0).' }
    }
    return {
      yaml: buildHpaYaml({
        name: cleanName,
        namespace: ns,
        targetKind: kind,
        targetName,
        minReplicas: min,
        maxReplicas: max,
        cpuUtilization: cpu,
        memoryUtilization: mem,
      }),
    }
  }

  const handleApplyHpa = async (e: React.FormEvent) => {
    e.preventDefault()
    const { yaml, err } = buildDraftYaml()
    if (err) {
      setHpaErr(err)
      return
    }
    setHpaBusy(true)
    setHpaErr('')
    try {
      const res = await api.applyYaml(yaml)
      const first = res.applied[0]
      setCreateHpaOpen(false)
      onChanged(`Applied HPA ${first?.namespace || ''}/${first?.name || hpaName} (${first?.action || 'created'})`)
    } catch (error) {
      setHpaErr((error as Error).message)
    } finally {
      setHpaBusy(false)
    }
  }

  const handleDeleteHpa = async (h: HPASummary) => {
    const key = `HPA/${h.namespace}/${h.name}`
    setBusyKey(key)
    try {
      await api.deleteResource('HorizontalPodAutoscaler', h.namespace, h.name)
      setDeleteConfirmKey(null)
      onChanged(`Deleted HPA ${h.namespace}/${h.name}`)
    } catch (error) {
      onChanged(`Delete HPA failed: ${(error as Error).message}`)
    } finally {
      setBusyKey(null)
    }
  }

  const quickScale = async (w: WorkloadSummary, delta: number) => {
    const next = Math.max(0, w.desiredReplicas + delta)
    setBusyKey(`${w.kind}/${w.namespace}/${w.name}`)
    try {
      await api.scaleWorkload(w.kind, w.namespace, w.name, next)
      onChanged(`Scaled ${w.kind}/${w.name} to ${next}`)
    } catch (e) {
      onChanged(`Scale failed: ${(e as Error).message}`)
    } finally {
      setBusyKey(null)
    }
  }

  const quickRestart = async (w: WorkloadSummary) => {
    setBusyKey(`${w.kind}/${w.namespace}/${w.name}`)
    try {
      await api.restartWorkload(w.kind, w.namespace, w.name)
      onChanged(`Triggered rollout restart for ${w.kind}/${w.name}`)
    } catch (e) {
      onChanged(`Restart failed: ${(e as Error).message}`)
    } finally {
      setBusyKey(null)
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto flex-1">
          <div className="relative flex-1 sm:flex-initial min-w-[180px]">
            <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={
                mode === 'pods'
                  ? 'Search pods, nodes, status...'
                  : kindFilter === 'HPA'
                    ? 'Search HPA, targets, metrics...'
                    : 'Search workloads, images...'
              }
              className={`pl-9 pr-3 py-1.5 rounded-xl border text-xs w-full sm:w-64 focus:outline-none focus:border-cyan-500 ${
                dark ? 'bg-[#0b1120] border-slate-800 text-slate-100' : 'bg-white border-slate-300 text-slate-900'
              }`}
            />
          </div>

          {mode === 'workloads' && (
            <div className={`flex flex-wrap items-center gap-1 p-1 rounded-xl border text-xs ${dark ? 'bg-[#0b1120] border-slate-800' : 'bg-white border-slate-200'}`}>
              {['all', 'Deployment', 'StatefulSet', 'DaemonSet', 'CronJob', 'Job', 'HPA'].map((k) => (
                <button
                  key={k}
                  onClick={() => setKindFilter(k)}
                  className={`px-2.5 py-1 rounded-lg font-medium cursor-pointer transition-colors ${
                    kindFilter === k
                      ? k === 'HPA'
                        ? dark
                          ? 'bg-pink-500/20 text-pink-300'
                          : 'bg-pink-50 text-pink-700'
                        : dark
                          ? 'bg-cyan-500/20 text-cyan-300'
                          : 'bg-cyan-50 text-cyan-700'
                      : dark
                        ? 'text-slate-400 hover:text-slate-200'
                        : 'text-slate-500 hover:text-slate-900'
                  }`}
                >
                  {k === 'all' ? 'All' : k === 'HPA' ? `HPA (${hpas.length})` : k}
                </button>
              ))}
            </div>
          )}

          <button
            onClick={() => setOnlyIssues((v) => !v)}
            className={`inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl border text-xs font-medium cursor-pointer transition-colors ${
              onlyIssues
                ? 'bg-rose-500/20 border-rose-500/40 text-rose-400'
                : dark
                  ? 'bg-[#0b1120] border-slate-800 text-slate-400 hover:text-slate-200'
                  : 'bg-white border-slate-200 text-slate-600 hover:text-slate-900'
            }`}
          >
            <AlertCircle className="w-3.5 h-3.5" />
            Issues Only
          </button>

          {mode === 'workloads' && canWrite && (
            <button
              onClick={() => {
                setKindFilter('HPA')
                setCreateHpaOpen((v) => (kindFilter === 'HPA' ? !v : true))
                setHpaErr('')
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-pink-500/15 hover:bg-pink-500/25 border border-pink-500/35 text-pink-400 text-xs font-semibold cursor-pointer transition-colors"
            >
              <Gauge className="w-3.5 h-3.5" />
              {createHpaOpen && kindFilter === 'HPA' ? 'Close HPA Form' : '+ New HPA'}
            </button>
          )}
        </div>
        <div className="text-xs font-mono text-slate-400">
          {mode === 'pods'
            ? `${filteredPods.length} Pods`
            : kindFilter === 'HPA'
              ? `${filteredHPAs.length} HPAs`
              : `${filteredWorkloads.length} Workloads`}
        </div>
      </div>

      {mode === 'workloads' ? (
        kindFilter === 'HPA' ? (
          <div className="space-y-4">
            {!metricsAvailable && (
              <div
                className={`rounded-2xl border px-4 py-3 flex items-center gap-2.5 text-xs ${
                  dark ? 'bg-amber-500/10 border-amber-500/30 text-amber-200' : 'bg-amber-50 border-amber-200 text-amber-900'
                }`}
              >
                <AlertCircle className="w-4 h-4 text-amber-400 shrink-0" />
                <span>
                  Metrics Server was not detected on this cluster. CPU and Memory utilization HPAs require{' '}
                  <code className="font-mono">metrics-server</code> and container <code className="font-mono">resources.requests</code> to scale automatically.
                </span>
              </div>
            )}

            {createHpaOpen && canWrite && (
              <form onSubmit={handleApplyHpa} className={`${cardCls} p-4 sm:p-5 space-y-4`}>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-sm font-bold flex items-center gap-2 text-pink-400">
                      <Gauge className="w-4 h-4" />
                      Create / Update HorizontalPodAutoscaler
                      <code className="text-[11px] font-mono px-1.5 py-0.5 rounded bg-slate-800/80 text-slate-300">autoscaling/v2</code>
                    </h3>
                    <p className="text-xs text-slate-400 mt-0.5">
                      Automatically scale a Deployment or StatefulSet based on live CPU/Memory utilization.
                    </p>
                  </div>
                </div>

                {scalableWorkloads.length === 0 ? (
                  <div className="text-xs text-amber-400 font-mono">
                    No Deployment or StatefulSet found in this namespace scope. Create a workload first or use YAML Studio.
                  </div>
                ) : (
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-6 gap-3 text-xs">
                    <div className="lg:col-span-2">
                      <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">Target Workload</label>
                      <select
                        value={hpaTargetKey}
                        onChange={(e) => {
                          setHpaTargetKey(e.target.value)
                          const [, , tName] = e.target.value.split('/')
                          if (tName && !hpaNameTouched) {
                            setHpaName(`${tName}-hpa`)
                          }
                        }}
                        className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                      >
                        {scalableWorkloads.map((w) => (
                          <option key={`${w.namespace}/${w.kind}/${w.name}`} value={`${w.namespace}/${w.kind}/${w.name}`}>
                            {w.namespace} / {w.kind} / {w.name}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div>
                      <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">HPA Name</label>
                      <input
                        value={hpaName}
                        onChange={(e) => {
                          setHpaNameTouched(true)
                          setHpaName(e.target.value)
                        }}
                        placeholder="my-app-hpa"
                        className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                      />
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      <div>
                        <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">Min</label>
                        <input
                          type="number"
                          min={0}
                          value={hpaMin}
                          onChange={(e) => setHpaMin(e.target.value)}
                          className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                        />
                      </div>
                      <div>
                        <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">Max</label>
                        <input
                          type="number"
                          min={1}
                          value={hpaMax}
                          onChange={(e) => setHpaMax(e.target.value)}
                          className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                        />
                      </div>
                    </div>
                    <div>
                      <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">Target CPU %</label>
                      <input
                        type="number"
                        min={1}
                        max={500}
                        value={hpaCpu}
                        onChange={(e) => setHpaCpu(e.target.value)}
                        placeholder="70"
                        className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                      />
                    </div>
                    <div>
                      <label className="block text-[10px] uppercase font-bold text-slate-400 mb-1">Target Mem % (opt)</label>
                      <input
                        type="number"
                        min={1}
                        max={500}
                        value={hpaMem}
                        onChange={(e) => setHpaMem(e.target.value)}
                        placeholder="e.g. 80"
                        className={`w-full px-2.5 py-2 rounded-xl border font-mono text-xs ${inputCls}`}
                      />
                    </div>
                  </div>
                )}

                {hpaErr && (
                  <div className="px-3 py-2 rounded-xl border border-rose-500/35 bg-rose-500/10 text-rose-300 text-xs font-mono">
                    {hpaErr}
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-end gap-2">
                  {onCreateManifest && (
                    <button
                      type="button"
                      onClick={() => {
                        const { yaml, err } = buildDraftYaml()
                        if (err) {
                          setHpaErr(err)
                          return
                        }
                        onCreateManifest(yaml)
                      }}
                      className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-xs font-semibold cursor-pointer ${
                        dark ? 'border-slate-700 bg-[#0d1424] hover:border-cyan-500 text-slate-200' : 'border-slate-300 bg-white hover:border-cyan-500 text-slate-700'
                      }`}
                    >
                      <FileCode2 className="w-3.5 h-3.5 text-cyan-400" />
                      Edit in YAML Studio
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setCreateHpaOpen(false)}
                    className="px-3 py-1.5 rounded-xl text-xs text-slate-400 hover:text-slate-200 cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={hpaBusy || scalableWorkloads.length === 0}
                    className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-xl bg-pink-500 hover:bg-pink-400 text-slate-950 text-xs font-bold cursor-pointer disabled:opacity-45"
                  >
                    {hpaBusy ? 'Applying...' : 'Apply HPA'}
                  </button>
                </div>
              </form>
            )}

            <div className={cardCls}>
              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse">
                  <thead>
                    <tr className={`border-b text-[11px] uppercase tracking-wider font-semibold whitespace-nowrap ${dark ? 'border-slate-800 text-slate-400 bg-[#0d1424]/70' : 'border-slate-200 text-slate-500 bg-slate-50'}`}>
                      <th className="py-3 px-4">Autoscaler</th>
                      <th className="py-3 px-3">Namespace</th>
                      <th className="py-3 px-3">Target</th>
                      <th className="py-3 px-3">Metrics (Current / Target)</th>
                      <th className="py-3 px-3">Min – Max</th>
                      <th className="py-3 px-3">Replicas</th>
                      <th className="py-3 px-3">Status</th>
                      <th className="py-3 px-3">Age</th>
                      <th className="py-3 px-4 text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody className={`divide-y text-xs ${dark ? 'divide-slate-800/60' : 'divide-slate-200'}`}>
                    {filteredHPAs.map((h) => {
                      const key = `HPA/${h.namespace}/${h.name}`
                      return (
                        <tr key={key} className={`transition-colors ${dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'}`}>
                          <td className="py-3 px-4">
                            <button
                              onClick={() => onInspect({ kind: 'HorizontalPodAutoscaler', namespace: h.namespace, name: h.name, raw: h })}
                              className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-pink-300' : 'text-pink-700'}`}
                            >
                              {h.name}
                            </button>
                          </td>
                          <td className="py-3 px-3 font-mono text-slate-400">{h.namespace}</td>
                          <td className="py-3 px-3">
                            <button
                              onClick={() => onInspect({ kind: h.targetKind, namespace: h.namespace, name: h.targetName })}
                              className="inline-flex items-center gap-1.5 font-mono text-xs hover:underline cursor-pointer"
                            >
                              <KindBadge kind={h.targetKind} />
                              <span className={dark ? 'text-cyan-300' : 'text-cyan-700'}>{h.targetName}</span>
                            </button>
                          </td>
                          <td className="py-3 px-3">
                            <div className="flex flex-wrap gap-1.5">
                              {(h.metrics || []).map((m, idx) => {
                                const curN = parsePctNumber(m.current)
                                const tgtN = parsePctNumber(m.target)
                                const tone =
                                  curN !== null && tgtN !== null
                                    ? curN >= tgtN
                                      ? 'border-amber-500/40 bg-amber-500/12 text-amber-300'
                                      : 'border-emerald-500/35 bg-emerald-500/10 text-emerald-300'
                                    : dark
                                      ? 'border-slate-700 bg-[#0d1424] text-slate-300'
                                      : 'border-slate-300 bg-slate-50 text-slate-700'
                                return (
                                  <span key={`${m.name}-${idx}`} className={`px-2 py-0.5 rounded-lg border font-mono text-[11px] ${tone}`}>
                                    {m.name}: <b>{m.current || '—'}</b> / {m.target}
                                  </span>
                                )
                              })}
                            </div>
                          </td>
                          <td className="py-3 px-3 font-mono text-slate-300">
                            {h.minReplicas} – {h.maxReplicas}
                          </td>
                          <td className="py-3 px-3 font-mono">
                            {h.currentReplicas !== h.desiredReplicas ? (
                              <span className="text-amber-400 font-bold">
                                {h.currentReplicas} → {h.desiredReplicas}
                              </span>
                            ) : (
                              <span className="text-emerald-400 font-bold">{h.currentReplicas} / {h.desiredReplicas}</span>
                            )}
                          </td>
                          <td className="py-3 px-3"><StatusBadge status={h.status} /></td>
                          <td className="py-3 px-3 font-mono text-slate-400">{formatAge(h.createdAt)}</td>
                          <td className="py-3 px-4 text-right">
                            <div className="inline-flex items-center gap-1.5">
                              <button
                                onClick={() => onInspect({ kind: 'HorizontalPodAutoscaler', namespace: h.namespace, name: h.name, initialTab: 'yaml', raw: h })}
                                className={`px-2.5 py-1 rounded-lg border text-[11px] font-mono cursor-pointer ${
                                  dark ? 'border-slate-700 bg-[#0d1424] hover:border-cyan-500 text-slate-200' : 'border-slate-300 bg-white hover:border-cyan-500 text-slate-700'
                                }`}
                              >
                                {canWrite ? 'Edit YAML' : 'YAML'}
                              </button>
                              {canWrite && (
                                deleteConfirmKey === key ? (
                                  <button
                                    disabled={busyKey === key}
                                    onClick={() => handleDeleteHpa(h)}
                                    className="px-2.5 py-1 rounded-lg bg-rose-500 text-white text-[11px] font-bold cursor-pointer"
                                  >
                                    Confirm
                                  </button>
                                ) : (
                                  <button
                                    onClick={() => setDeleteConfirmKey(key)}
                                    className={`p-1.5 rounded-lg border cursor-pointer ${
                                      dark ? 'border-slate-700 bg-[#0d1424] hover:border-rose-500/60 text-slate-400 hover:text-rose-400' : 'border-slate-300 bg-white hover:border-rose-500 text-slate-500 hover:text-rose-600'
                                    }`}
                                    title="Delete HPA"
                                  >
                                    <Trash2 className="w-3.5 h-3.5" />
                                  </button>
                                )
                              )}
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                    {filteredHPAs.length === 0 && (
                      <tr>
                        <td colSpan={9} className="py-12 text-center text-slate-500">
                          No HorizontalPodAutoscalers found in this scope.{' '}
                          {canWrite && (
                            <button
                              onClick={() => setCreateHpaOpen(true)}
                              className="text-pink-400 underline ml-1 cursor-pointer"
                            >
                              Create first HPA
                            </button>
                          )}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        ) : (
        <div className={cardCls}>
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className={`border-b text-[11px] uppercase tracking-wider font-semibold whitespace-nowrap ${dark ? 'border-slate-800 text-slate-400 bg-[#0d1424]/70' : 'border-slate-200 text-slate-500 bg-slate-50'}`}>
                  <th className="py-3 px-4">Workload</th>
                  <th className="py-3 px-3">Kind</th>
                  <th className="py-3 px-3">Namespace</th>
                  <th className="py-3 px-3">Status</th>
                  <th className="py-3 px-3">Replicas</th>
                  <th className="py-3 px-3">Images</th>
                  <th className="py-3 px-3">Age</th>
                  <th className="py-3 px-4 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className={`divide-y text-xs ${dark ? 'divide-slate-800/60' : 'divide-slate-200'}`}>
                {filteredWorkloads.map((w) => {
                  const key = `${w.kind}/${w.namespace}/${w.name}`
                  const scalable = w.kind === 'Deployment' || w.kind === 'StatefulSet'
                  const linkedHpa = scalable ? hpaByTarget.get(`${w.namespace}/${w.kind.toLowerCase()}/${w.name}`) : undefined
                  return (
                    <tr key={key} className={`transition-colors ${dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'}`}>
                      <td className="py-3 px-4">
                        <button
                          onClick={() => onInspect({ kind: w.kind, namespace: w.namespace, name: w.name, raw: w })}
                          className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}
                        >
                          {w.name}
                        </button>
                      </td>
                      <td className="py-3 px-3"><KindBadge kind={w.kind} /></td>
                      <td className="py-3 px-3 font-mono text-slate-400">{w.namespace}</td>
                      <td className="py-3 px-3"><StatusBadge status={w.status} /></td>
                      <td className="py-3 px-3 font-mono whitespace-nowrap">
                        {w.kind === 'CronJob' ? (
                          <span className="text-amber-400">{w.schedule}</span>
                        ) : (
                          <span className="inline-flex items-center gap-2">
                            <span className={w.readyReplicas < w.desiredReplicas ? 'text-amber-500 font-bold' : 'text-emerald-500 font-bold'}>
                              {w.readyReplicas}/{w.desiredReplicas}
                            </span>
                            {linkedHpa && (
                              <button
                                onClick={() => onInspect({ kind: 'HorizontalPodAutoscaler', namespace: linkedHpa.namespace, name: linkedHpa.name, raw: linkedHpa })}
                                className="px-1.5 py-0.5 rounded-md bg-pink-500/15 border border-pink-500/30 text-pink-400 text-[10px] font-semibold hover:bg-pink-500/25 cursor-pointer"
                                title={`Autoscaled by ${linkedHpa.name}`}
                              >
                                HPA {linkedHpa.minReplicas}–{linkedHpa.maxReplicas}
                              </button>
                            )}
                          </span>
                        )}
                      </td>
                      <td className="py-3 px-3 font-mono text-slate-400 max-w-[260px] truncate">{w.images.join(', ')}</td>
                      <td className="py-3 px-3 font-mono text-slate-400">{formatAge(w.createdAt)}</td>
                      <td className="py-3 px-4 text-right">
                        {canWrite ? (
                          <div className="inline-flex items-center gap-1.5">
                            {scalable && (
                              <div className={`inline-flex items-center rounded-lg border ${dark ? 'border-slate-700 bg-[#0d1424]' : 'border-slate-300 bg-white'}`}>
                                <button
                                  disabled={busyKey === key || w.desiredReplicas <= 0}
                                  onClick={() => quickScale(w, -1)}
                                  className="p-1 hover:bg-slate-800/30 disabled:opacity-40 cursor-pointer"
                                  title="Scale -1"
                                >
                                  <Minus className="w-3 h-3" />
                                </button>
                                <button
                                  disabled={busyKey === key}
                                  onClick={() => quickScale(w, 1)}
                                  className="p-1 hover:bg-slate-800/30 cursor-pointer"
                                  title="Scale +1"
                                >
                                  <Plus className="w-3 h-3" />
                                </button>
                              </div>
                            )}
                            {(scalable || w.kind === 'DaemonSet') && (
                              <button
                                disabled={busyKey === key}
                                onClick={() => quickRestart(w)}
                                className={`p-1.5 rounded-lg border cursor-pointer ${dark ? 'border-slate-700 bg-[#0d1424] hover:border-cyan-500 text-slate-300' : 'border-slate-300 bg-white hover:border-cyan-500 text-slate-700'}`}
                                title="Rollout Restart"
                              >
                                <RotateCw className={`w-3.5 h-3.5 ${busyKey === key ? 'animate-spin text-cyan-400' : ''}`} />
                              </button>
                            )}
                          </div>
                        ) : (
                          <button
                            onClick={() => onInspect({ kind: w.kind, namespace: w.namespace, name: w.name, raw: w })}
                            className="text-[11px] font-mono text-slate-400 hover:text-cyan-400 cursor-pointer"
                          >
                            Inspect
                          </button>
                        )}
                      </td>
                    </tr>
                  )
                })}
                {filteredWorkloads.length === 0 && (
                  <tr>
                    <td colSpan={8} className="py-12 text-center text-slate-500">
                      No workloads match your filter.{' '}
                      {(search || onlyIssues || kindFilter !== 'all') && (
                        <button
                          onClick={() => {
                            setSearch('')
                            setOnlyIssues(false)
                            setKindFilter('all')
                          }}
                          className="text-cyan-400 underline ml-1 cursor-pointer"
                        >
                          Clear filters
                        </button>
                      )}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
        )
      ) : (
        <div className={cardCls}>
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className={`border-b text-[11px] uppercase tracking-wider font-semibold whitespace-nowrap ${dark ? 'border-slate-800 text-slate-400 bg-[#0d1424]/70' : 'border-slate-200 text-slate-500 bg-slate-50'}`}>
                  <th className="py-3 px-4">Pod</th>
                  <th className="py-3 px-3">Namespace</th>
                  <th className="py-3 px-3">Status</th>
                  <th className="py-3 px-3">Ready</th>
                  <th className="py-3 px-3">Restarts</th>
                  <th className="py-3 px-3">Node</th>
                  <th className="py-3 px-3">CPU / Mem</th>
                  <th className="py-3 px-3">Age</th>
                  <th className="py-3 px-4 text-right">Streams</th>
                </tr>
              </thead>
              <tbody className={`divide-y text-xs ${dark ? 'divide-slate-800/60' : 'divide-slate-200'}`}>
                {filteredPods.map((p) => (
                  <tr key={`${p.namespace}/${p.name}`} className={`transition-colors ${dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'}`}>
                    <td className="py-3 px-4">
                      <button
                        onClick={() => onInspect({ kind: 'Pod', namespace: p.namespace, name: p.name, raw: p })}
                        className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}
                      >
                        {p.name}
                      </button>
                    </td>
                    <td className="py-3 px-3 font-mono text-slate-400">{p.namespace}</td>
                    <td className="py-3 px-3"><StatusBadge status={p.statusReason} /></td>
                    <td className="py-3 px-3 font-mono">{p.ready}</td>
                    <td className={`py-3 px-3 font-mono ${p.restarts > 0 ? 'text-amber-500 font-bold' : 'text-slate-400'}`}>{p.restarts}</td>
                    <td className="py-3 px-3 font-mono text-slate-400">{p.nodeName || '—'}</td>
                    <td className="py-3 px-3 font-mono">
                      {formatCores(p.cpuUsageMilli)} / {formatMemoryMiB(p.memoryUsageMiB)}
                    </td>
                    <td className="py-3 px-3 font-mono text-slate-400">{formatAge(p.createdAt)}</td>
                    <td className="py-3 px-4 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          onClick={() => onInspect({ kind: 'Pod', namespace: p.namespace, name: p.name, initialTab: 'logs', raw: p })}
                          className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border cursor-pointer ${
                            dark ? 'bg-[#0d1424] border-slate-700 hover:border-cyan-500 text-slate-200' : 'bg-white border-slate-300 hover:border-cyan-500 text-slate-700'
                          }`}
                        >
                          <ScrollText className="w-3 h-3 text-cyan-500" />
                          Logs
                        </button>
                        {canWrite && (
                          <button
                            onClick={() => onInspect({ kind: 'Pod', namespace: p.namespace, name: p.name, initialTab: 'terminal', raw: p })}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-cyan-500/15 border border-cyan-500/35 hover:bg-cyan-500/25 text-cyan-400 cursor-pointer"
                          >
                            <Terminal className="w-3 h-3" />
                            Shell
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
                {filteredPods.length === 0 && (
                  <tr>
                    <td colSpan={9} className="py-12 text-center text-slate-500">
                      No pods match your filter.{' '}
                      {(search || onlyIssues) && (
                        <button
                          onClick={() => {
                            setSearch('')
                            setOnlyIssues(false)
                          }}
                          className="text-cyan-400 underline ml-1 cursor-pointer"
                        >
                          Clear filters
                        </button>
                      )}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  )
}
