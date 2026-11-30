import { useEffect, useState } from 'react'
import { ArrowRightLeft, Check, Copy, Cpu, Globe, HardDrive, KeyRound, Lock, Network, Plus, Radio, Server, Trash2 } from 'lucide-react'
import type {
  ConfigMapSummary,
  EventSummary,
  IngressSummary,
  InspectedResource,
  NodeSummary,
  PodSummary,
  PortForwardRule,
  PVCSummary,
  SecretSummary,
  ServiceSummary,
} from '../../types/k8s'
import { api, formatAge, formatCores, formatMemoryMiB } from '../../lib/api'
import { KindBadge, StatusBadge } from '../shared/StatusBadge'

export function NetworkingView({
  services,
  ingresses,
  pods = [],
  portForwards = [],
  canWrite = true,
  dark,
  onInspect,
  onChanged,
}: {
  services: ServiceSummary[]
  ingresses: IngressSummary[]
  pods?: PodSummary[]
  portForwards?: PortForwardRule[]
  canWrite?: boolean
  dark: boolean
  onInspect: (res: InspectedResource) => void
  onChanged?: (msg: string) => void
}) {
  const cardCls = `rounded-2xl border overflow-hidden ${dark ? 'bg-[#0b1120]/85 border-slate-800/80' : 'bg-white border-slate-200 shadow-sm'}`
  const divCls = dark ? 'divide-slate-800/60' : 'divide-slate-200'
  const headCls = dark ? 'border-slate-800 text-slate-400 bg-[#0d1424]/70' : 'border-slate-200 text-slate-500 bg-slate-50'
  const rowCls = dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'
  const inputCls = dark
    ? 'bg-[#080d1a] border-slate-700 text-slate-100 placeholder:text-slate-500'
    : 'bg-white border-slate-300 text-slate-900 placeholder:text-slate-400'

  const [formOpen, setFormOpen] = useState(false)
  const [targetKind, setTargetKind] = useState<'Service' | 'Pod'>('Service')
  const [selectedTarget, setSelectedTarget] = useState('')
  const [targetPort, setTargetPort] = useState('3306')
  const [listenPort, setListenPort] = useState('3306')
  const [listenAddr, setListenAddr] = useState<'0.0.0.0' | '127.0.0.1'>('0.0.0.0')
  const [busy, setBusy] = useState(false)
  const [errMsg, setErrMsg] = useState('')
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const hostName = typeof window !== 'undefined' ? window.location.hostname : 'vps-ip'

  useEffect(() => {
    if (targetKind === 'Service') {
      if (services.length > 0 && !services.some((s) => `${s.namespace}/${s.name}` === selectedTarget)) {
        const first = services[0]
        setSelectedTarget(`${first.namespace}/${first.name}`)
        const p = first.ports?.[0]?.port
        if (p) {
          setTargetPort(String(p))
          setListenPort(String(p))
        }
      }
    } else if (pods.length > 0 && !pods.some((p) => `${p.namespace}/${p.name}` === selectedTarget)) {
      const first = pods[0]
      setSelectedTarget(`${first.namespace}/${first.name}`)
      const p = first.containers?.[0]?.ports?.[0]
      if (p) {
        setTargetPort(String(p))
        setListenPort(String(p))
      }
    }
  }, [targetKind, services, pods, selectedTarget])

  const handleSelectTarget = (key: string) => {
    setSelectedTarget(key)
    const [ns, name] = key.split('/')
    if (targetKind === 'Service') {
      const svc = services.find((s) => s.namespace === ns && s.name === name)
      const p = svc?.ports?.[0]?.port
      if (p) {
        setTargetPort(String(p))
        setListenPort(String(p))
      }
    } else {
      const pod = pods.find((p) => p.namespace === ns && p.name === name)
      const p = pod?.containers?.[0]?.ports?.[0]
      if (p) {
        setTargetPort(String(p))
        setListenPort(String(p))
      }
    }
  }

  const handleCreateForward = async (e: React.FormEvent) => {
    e.preventDefault()
    const [ns, name] = selectedTarget.split('/')
    const tp = Number(targetPort)
    const lp = Number(listenPort)
    if (!ns || !name || !Number.isInteger(tp) || !Number.isInteger(lp) || tp < 1 || lp < 1) {
      setErrMsg('Select a valid target resource and numeric ports (1-65535)')
      return
    }
    setBusy(true)
    setErrMsg('')
    try {
      const rule = await api.createPortForward({
        targetKind,
        namespace: ns,
        targetName: name,
        targetPort: tp,
        listenAddr,
        listenPort: lp,
      })
      onChanged?.(`Forwarded ${rule.listenAddr}:${rule.listenPort} -> ${rule.namespace}/${rule.targetName}:${rule.targetPort}`)
      setFormOpen(false)
    } catch (err) {
      setErrMsg((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const handleDeleteForward = async (pf: PortForwardRule) => {
    setBusy(true)
    setErrMsg('')
    try {
      await api.deletePortForward(pf.id)
      onChanged?.(`Stopped forward on port ${pf.listenPort}`)
    } catch (err) {
      setErrMsg((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-6">
      {/* Host TCP Port Forwards (VPS Global Exposure) */}
      <div className={cardCls}>
        <div className={`px-4 py-3 border-b flex flex-wrap items-center justify-between gap-2 ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
          <div>
            <div className="flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-violet-400">
              <ArrowRightLeft className="w-4 h-4" />
              Host Port Forwards ({portForwards.length})
            </div>
            <p className={`text-[11px] mt-0.5 ${dark ? 'text-slate-400' : 'text-slate-500'}`}>
              Expose Kubernetes Services or Pods directly onto the VPS host IP (e.g. MySQL, Redis, Postgres via <span className="font-mono">{hostName}:port</span>).
            </p>
          </div>
          {canWrite && (
            <button
              type="button"
              onClick={() => {
                setErrMsg('')
                setFormOpen((v) => !v)
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-cyan-500/15 hover:bg-cyan-500/25 border border-cyan-500/35 text-cyan-300 text-xs font-semibold cursor-pointer transition-colors"
            >
              <Plus className="w-3.5 h-3.5" />
              {formOpen ? 'Close' : 'Forward Port'}
            </button>
          )}
        </div>

        {formOpen && canWrite && (
          <form
            onSubmit={handleCreateForward}
            className={`p-4 border-b space-y-3 text-xs ${dark ? 'border-slate-800/80 bg-[#0d1424]/60' : 'border-slate-200 bg-slate-50'}`}
          >
            {errMsg && (
              <div className="px-3 py-2 rounded-xl border border-rose-500/35 bg-rose-500/12 text-rose-300 font-mono text-[11px]">
                {errMsg}
              </div>
            )}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-6 gap-2.5 items-end">
              <div>
                <label className="block text-[10px] uppercase tracking-wider text-slate-400 font-semibold mb-1">Kind</label>
                <select
                  value={targetKind}
                  onChange={(e) => setTargetKind(e.target.value as 'Service' | 'Pod')}
                  className={`w-full rounded-xl border px-2.5 py-2 text-xs outline-none focus:border-cyan-500 ${inputCls}`}
                >
                  <option value="Service">Service</option>
                  <option value="Pod">Pod</option>
                </select>
              </div>
              <div className="lg:col-span-2">
                <label className="block text-[10px] uppercase tracking-wider text-slate-400 font-semibold mb-1">
                  Target {targetKind}
                </label>
                <select
                  value={selectedTarget}
                  onChange={(e) => handleSelectTarget(e.target.value)}
                  className={`w-full rounded-xl border px-2.5 py-2 text-xs font-mono outline-none focus:border-cyan-500 ${inputCls}`}
                >
                  {targetKind === 'Service'
                    ? services.map((s) => (
                        <option key={`${s.namespace}/${s.name}`} value={`${s.namespace}/${s.name}`}>
                          {s.namespace} / {s.name}
                        </option>
                      ))
                    : pods.map((p) => (
                        <option key={`${p.namespace}/${p.name}`} value={`${p.namespace}/${p.name}`}>
                          {p.namespace} / {p.name}
                        </option>
                      ))}
                </select>
              </div>
              <div>
                <label className="block text-[10px] uppercase tracking-wider text-slate-400 font-semibold mb-1">K8s Port</label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={targetPort}
                  onChange={(e) => setTargetPort(e.target.value)}
                  className={`w-full rounded-xl border px-2.5 py-2 text-xs font-mono outline-none focus:border-cyan-500 ${inputCls}`}
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase tracking-wider text-slate-400 font-semibold mb-1">VPS Host Port</label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={listenPort}
                  onChange={(e) => setListenPort(e.target.value)}
                  className={`w-full rounded-xl border px-2.5 py-2 text-xs font-mono outline-none focus:border-cyan-500 ${inputCls}`}
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase tracking-wider text-slate-400 font-semibold mb-1">Exposure</label>
                <select
                  value={listenAddr}
                  onChange={(e) => setListenAddr(e.target.value as '0.0.0.0' | '127.0.0.1')}
                  className={`w-full rounded-xl border px-2.5 py-2 text-xs outline-none focus:border-cyan-500 ${inputCls}`}
                >
                  <option value="0.0.0.0">0.0.0.0 (Global VPS)</option>
                  <option value="127.0.0.1">127.0.0.1 (Localhost)</option>
                </select>
              </div>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
              <span className="text-[11px] text-slate-400 font-mono">
                Preview: {listenAddr === '0.0.0.0' ? `${hostName}:${listenPort}` : `127.0.0.1:${listenPort}`} → {selectedTarget || 'target'}:{targetPort}
              </span>
              <button
                type="submit"
                disabled={busy || !selectedTarget}
                className="px-4 py-1.5 rounded-xl bg-gradient-to-r from-cyan-500 to-blue-500 hover:from-cyan-400 hover:to-blue-400 text-slate-950 font-bold text-xs cursor-pointer disabled:opacity-50"
              >
                {busy ? 'Binding Port...' : 'Start Port Forward'}
              </button>
            </div>
          </form>
        )}

        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className={`border-b text-[11px] uppercase whitespace-nowrap ${headCls}`}>
                <th className="py-2.5 px-4">VPS Endpoint</th>
                <th className="py-2.5 px-3">Kubernetes Target</th>
                <th className="py-2.5 px-3">Active Pod</th>
                <th className="py-2.5 px-3">Status</th>
                {canWrite && <th className="py-2.5 px-4 text-right">Action</th>}
              </tr>
            </thead>
            <tbody className={`divide-y ${divCls}`}>
              {portForwards.map((pf) => {
                const displayEndpoint = pf.listenAddr === '0.0.0.0' ? `${hostName}:${pf.listenPort}` : `127.0.0.1:${pf.listenPort}`
                return (
                  <tr key={pf.id} className={rowCls}>
                    <td className="py-3 px-4 font-mono">
                      <div className="flex items-center gap-2">
                        <span className={`font-bold ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}>{displayEndpoint}</span>
                        <span
                          className={`px-1.5 py-0.5 rounded text-[10px] border ${
                            pf.listenAddr === '0.0.0.0'
                              ? 'bg-violet-500/15 border-violet-500/30 text-violet-300'
                              : 'bg-slate-700/40 border-slate-700 text-slate-400'
                          }`}
                        >
                          {pf.listenAddr === '0.0.0.0' ? 'Global' : 'Local'}
                        </span>
                        <button
                          type="button"
                          onClick={() => {
                            navigator.clipboard.writeText(displayEndpoint)
                            setCopiedId(pf.id)
                            setTimeout(() => setCopiedId(null), 1500)
                          }}
                          title="Copy endpoint"
                          className="p-1 rounded hover:bg-slate-800/60 text-slate-400 hover:text-cyan-300 cursor-pointer"
                        >
                          {copiedId === pf.id ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
                        </button>
                      </div>
                    </td>
                    <td className="py-3 px-3 font-mono">
                      <button
                        type="button"
                        onClick={() => onInspect({ kind: pf.targetKind, namespace: pf.namespace, name: pf.targetName })}
                        className="hover:underline text-left cursor-pointer"
                      >
                        <span className="text-slate-400">{pf.targetKind}/</span>
                        <span className={dark ? 'text-slate-200' : 'text-slate-800'}>{pf.namespace}/{pf.targetName}</span>
                        <span className="text-emerald-400">:{pf.targetPort}</span>
                      </button>
                    </td>
                    <td className="py-3 px-3 font-mono text-slate-400">{pf.podName || '—'}</td>
                    <td className="py-3 px-3">
                      {pf.active ? (
                        <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[11px] bg-emerald-500/15 text-emerald-400 border border-emerald-500/30">
                          <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse" />
                          Listening
                        </span>
                      ) : (
                        <span
                          title={pf.lastError || 'Reconnecting'}
                          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[11px] bg-amber-500/15 text-amber-300 border border-amber-500/30 max-w-[200px] truncate"
                        >
                          <span className="w-1.5 h-1.5 rounded-full bg-amber-400" />
                          {pf.lastError || 'Reconnecting...'}
                        </span>
                      )}
                    </td>
                    {canWrite && (
                      <td className="py-3 px-4 text-right">
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => handleDeleteForward(pf)}
                          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-rose-500/30 text-rose-300 hover:bg-rose-500/15 text-[11px] cursor-pointer disabled:opacity-40"
                        >
                          <Trash2 className="w-3 h-3" />
                          Stop
                        </button>
                      </td>
                    )}
                  </tr>
                )
              })}
              {portForwards.length === 0 && (
                <tr>
                  <td colSpan={canWrite ? 5 : 4} className="py-6 text-center text-slate-500">
                    No active host port forwards. Click <span className="text-cyan-400 font-semibold">+ Forward Port</span> above to expose a Service or Pod onto your VPS IP.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
      <div className={cardCls}>
        <div className={`px-4 py-3 border-b flex items-center justify-between ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
          <div className="flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-cyan-500">
            <Globe className="w-4 h-4" />
            Ingresses & Public Routes ({ingresses.length})
          </div>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className={`border-b text-[11px] uppercase whitespace-nowrap ${headCls}`}>
                <th className="py-3 px-4">Route Name</th>
                <th className="py-3 px-3">Namespace</th>
                <th className="py-3 px-3">Hosts</th>
                <th className="py-3 px-3">Backends</th>
                <th className="py-3 px-3">TLS</th>
                <th className="py-3 px-3">Age</th>
              </tr>
            </thead>
            <tbody className={`divide-y ${divCls}`}>
              {ingresses.map((ing) => (
                <tr key={`${ing.namespace}/${ing.name}`} className={rowCls}>
                  <td className="py-3 px-4">
                    <button
                      onClick={() => onInspect({ kind: 'Ingress', namespace: ing.namespace, name: ing.name, raw: ing })}
                      className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}
                    >
                      {ing.name}
                    </button>
                  </td>
                  <td className="py-3 px-3 font-mono text-slate-400">{ing.namespace}</td>
                  <td className={`py-3 px-3 font-mono ${dark ? 'text-sky-300' : 'text-sky-700'}`}>{ing.hosts.join(', ') || '—'}</td>
                  <td className="py-3 px-3 font-mono text-slate-400">
                    {ing.rules.map((r) => `${r.path} → ${r.serviceName}:${r.servicePort}`).join(' | ')}
                  </td>
                  <td className="py-3 px-3">
                    {ing.tls ? (
                      <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-500 border border-emerald-500/30">
                        <Lock className="w-3 h-3" /> HTTPS
                      </span>
                    ) : (
                      <span className="text-slate-500">HTTP</span>
                    )}
                  </td>
                  <td className="py-3 px-3 font-mono text-slate-400">{formatAge(ing.createdAt)}</td>
                </tr>
              ))}
              {ingresses.length === 0 && (
                <tr><td colSpan={6} className="py-8 text-center text-slate-500">No ingresses in this namespace</td></tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      <div className={cardCls}>
        <div className={`px-4 py-3 border-b flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-emerald-500 ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
          <Network className="w-4 h-4" />
          Kubernetes Services ({services.length})
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className={`border-b text-[11px] uppercase whitespace-nowrap ${headCls}`}>
                <th className="py-3 px-4">Service</th>
                <th className="py-3 px-3">Namespace</th>
                <th className="py-3 px-3">Type</th>
                <th className="py-3 px-3">Cluster IP</th>
                <th className="py-3 px-3">External IP</th>
                <th className="py-3 px-3">Ports</th>
                <th className="py-3 px-3">Endpoints</th>
                {canWrite && <th className="py-3 px-4 text-right">Expose</th>}
              </tr>
            </thead>
            <tbody className={`divide-y ${divCls}`}>
              {services.map((s) => (
                <tr key={`${s.namespace}/${s.name}`} className={rowCls}>
                  <td className="py-3 px-4">
                    <button
                      onClick={() => onInspect({ kind: 'Service', namespace: s.namespace, name: s.name, raw: s })}
                      className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-emerald-300' : 'text-emerald-700'}`}
                    >
                      {s.name}
                    </button>
                  </td>
                  <td className="py-3 px-3 font-mono text-slate-400">{s.namespace}</td>
                  <td className="py-3 px-3 font-mono">{s.type}</td>
                  <td className="py-3 px-3 font-mono text-slate-400">{s.clusterIp}</td>
                  <td className={`py-3 px-3 font-mono ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}>{s.externalIp || '—'}</td>
                  <td className="py-3 px-3 font-mono text-slate-400">
                    {s.ports.map((p) => `${p.port}→${p.targetPort}/${p.protocol}`).join(', ')}
                  </td>
                  <td className="py-3 px-3 font-mono">{s.endpoints}</td>
                  {canWrite && (
                    <td className="py-3 px-4 text-right">
                      <button
                        type="button"
                        onClick={() => {
                          setTargetKind('Service')
                          setSelectedTarget(`${s.namespace}/${s.name}`)
                          const p = s.ports?.[0]?.port
                          if (p) {
                            setTargetPort(String(p))
                            setListenPort(String(p))
                          }
                          setFormOpen(true)
                          setErrMsg('')
                        }}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-violet-500/15 hover:bg-violet-500/25 border border-violet-500/35 text-violet-300 text-[11px] font-semibold cursor-pointer"
                      >
                        <ArrowRightLeft className="w-3 h-3" />
                        Forward
                      </button>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}

export function StorageAndConfigView({
  pvcs,
  configMaps,
  secrets,
  activeNamespace,
  dark,
  canWrite = true,
  onInspect,
  onCreateManifest,
}: {
  pvcs: PVCSummary[]
  configMaps: ConfigMapSummary[]
  secrets: SecretSummary[]
  activeNamespace: string
  dark: boolean
  canWrite?: boolean
  onInspect: (res: InspectedResource) => void
  onCreateManifest: (yaml: string) => void
}) {
  const targetNS = activeNamespace === 'all' ? 'default' : activeNamespace
  const cardCls = `rounded-2xl border overflow-hidden ${dark ? 'bg-[#0b1120]/85 border-slate-800/80' : 'bg-white border-slate-200 shadow-sm'}`
  const divCls = dark ? 'divide-slate-800/60' : 'divide-slate-200'
  const headCls = dark ? 'border-slate-800 text-slate-400 bg-[#0d1424]/70' : 'border-slate-200 text-slate-500 bg-slate-50'
  const rowCls = dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'
  const btnCls = `inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border text-[11px] font-semibold cursor-pointer transition-colors ${
    dark ? 'bg-[#0d1424] border-slate-700 hover:border-cyan-500 text-cyan-300' : 'bg-white border-slate-300 hover:border-cyan-500 text-cyan-700'
  }`

  const pvcTemplate = `apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: app-data-pvc
  namespace: ${targetNS}
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 5Gi
`

  const configMapTemplate = `apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config
  namespace: ${targetNS}
data:
  APP_ENV: production
  LOG_LEVEL: info
`

  const secretTemplate = `apiVersion: v1
kind: Secret
metadata:
  name: app-secret
  namespace: ${targetNS}
type: Opaque
stringData:
  API_KEY: replace-with-secret-value
`

  return (
    <div className="space-y-6">
      <div className={cardCls}>
        <div className={`px-4 py-3 border-b flex flex-wrap items-center justify-between gap-2 ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
          <div className="flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-orange-500">
            <HardDrive className="w-4 h-4" />
            Persistent Volume Claims ({pvcs.length})
          </div>
          {canWrite && (
            <button onClick={() => onCreateManifest(pvcTemplate)} className={btnCls}>
              <Plus className="w-3.5 h-3.5" />
              New PVC
            </button>
          )}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className={`border-b text-[11px] uppercase whitespace-nowrap ${headCls}`}>
                <th className="py-3 px-4">PVC Name</th>
                <th className="py-3 px-3">Namespace</th>
                <th className="py-3 px-3">Status</th>
                <th className="py-3 px-3">Capacity</th>
                <th className="py-3 px-3">StorageClass</th>
                <th className="py-3 px-3">Access Modes</th>
              </tr>
            </thead>
            <tbody className={`divide-y ${divCls}`}>
              {pvcs.map((p) => (
                <tr key={`${p.namespace}/${p.name}`} className={rowCls}>
                  <td className="py-3 px-4">
                    <button
                      onClick={() => onInspect({ kind: 'PersistentVolumeClaim', namespace: p.namespace, name: p.name, raw: p })}
                      className={`font-mono font-bold hover:underline cursor-pointer ${dark ? 'text-orange-300' : 'text-orange-700'}`}
                    >
                      {p.name}
                    </button>
                  </td>
                  <td className="py-3 px-3 font-mono text-slate-400">{p.namespace}</td>
                  <td className="py-3 px-3"><StatusBadge status={p.status} /></td>
                  <td className="py-3 px-3 font-mono font-bold">{p.capacity}</td>
                  <td className="py-3 px-3 font-mono text-slate-400">{p.storageClass || 'default'}</td>
                  <td className="py-3 px-3 font-mono text-slate-400">{p.accessModes.join(', ')}</td>
                </tr>
              ))}
              {pvcs.length === 0 && (
                <tr><td colSpan={6} className="py-8 text-center text-slate-500">No PVCs found</td></tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className={cardCls}>
          <div className={`px-4 py-3 border-b flex items-center justify-between ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
            <span className="text-xs font-bold uppercase tracking-wider text-cyan-500">
              ConfigMaps ({configMaps.length})
            </span>
            {canWrite && (
              <button onClick={() => onCreateManifest(configMapTemplate)} className={btnCls}>
                <Plus className="w-3.5 h-3.5" />
                New ConfigMap
              </button>
            )}
          </div>
          <div className={`divide-y text-xs ${divCls}`}>
            {configMaps.map((cm) => (
              <div
                key={`${cm.namespace}/${cm.name}`}
                onClick={() => onInspect({ kind: 'ConfigMap', namespace: cm.namespace, name: cm.name, raw: cm })}
                className={`p-3.5 cursor-pointer flex items-center justify-between gap-2 ${rowCls}`}
              >
                <div>
                  <div className={`font-mono font-bold ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}>{cm.name}</div>
                  <div className="text-[11px] font-mono text-slate-400 mt-0.5">
                    {cm.namespace} • keys: {cm.keys.join(', ') || 'none'}
                  </div>
                </div>
                <span className="font-mono text-slate-500">{formatAge(cm.createdAt)}</span>
              </div>
            ))}
          </div>
        </div>

        <div className={cardCls}>
          <div className={`px-4 py-3 border-b flex items-center justify-between ${dark ? 'border-slate-800/80' : 'border-slate-200'}`}>
            <span className="flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-violet-500">
              <KeyRound className="w-4 h-4" />
              Secrets ({secrets.length})
            </span>
            {canWrite && (
              <button onClick={() => onCreateManifest(secretTemplate)} className={btnCls}>
                <Plus className="w-3.5 h-3.5" />
                New Secret
              </button>
            )}
          </div>
          <div className={`divide-y text-xs ${divCls}`}>
            {secrets.map((sec) => (
              <div
                key={`${sec.namespace}/${sec.name}`}
                onClick={() => onInspect({ kind: 'Secret', namespace: sec.namespace, name: sec.name, raw: sec })}
                className={`p-3.5 cursor-pointer flex items-center justify-between gap-2 ${rowCls}`}
              >
                <div>
                  <div className={`font-mono font-bold ${dark ? 'text-violet-300' : 'text-violet-700'}`}>{sec.name}</div>
                  <div className="text-[11px] font-mono text-slate-400 mt-0.5">
                    {sec.namespace} • {sec.type} • {sec.keys.length} keys
                  </div>
                </div>
                <span className="font-mono text-slate-500">{sec.dataSize} B</span>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

export function NodesView({
  nodes,
  dark,
  onInspect,
}: {
  nodes: NodeSummary[]
  dark: boolean
  onInspect: (res: InspectedResource) => void
}) {
  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 xl:grid-cols-3 gap-4">
      {nodes.map((n) => {
        const cpuTotalMilli = Math.max(1, n.cpuCapacityCores * 1000)
        const cpuPct = Math.min(100, (n.cpuUsedMilli / cpuTotalMilli) * 100)
        const memPct = Math.min(100, (n.memUsedMiB / Math.max(1, n.memCapacityMiB)) * 100)
        return (
          <div
            key={n.name}
            onClick={() => onInspect({ kind: 'Node', namespace: '', name: n.name, raw: n })}
            className={`rounded-2xl border p-5 cursor-pointer transition-all hover:border-cyan-500/45 ${
              dark ? 'bg-[#0b1120]/85 border-slate-800/80' : 'bg-white border-slate-200 shadow-sm'
            }`}
          >
            <div className="flex items-start justify-between gap-2 mb-3">
              <div>
                <div className="flex items-center gap-2">
                  <Server className="w-4 h-4 text-teal-500" />
                  <span className={`font-mono font-bold text-sm ${dark ? 'text-slate-100' : 'text-slate-900'}`}>{n.name}</span>
                </div>
                <div className="flex flex-wrap gap-1.5 mt-1.5">
                  {n.roles.map((r) => (
                    <span
                      key={r}
                      className={`px-2 py-0.5 rounded-md text-[10px] font-mono border ${
                        dark ? 'bg-teal-500/15 text-teal-300 border-teal-500/30' : 'bg-teal-50 text-teal-700 border-teal-200'
                      }`}
                    >
                      {r}
                    </span>
                  ))}
                </div>
              </div>
              <StatusBadge status={n.status} />
            </div>

            <div className="space-y-3 my-4 text-xs">
              <div>
                <div className="flex justify-between font-mono mb-1">
                  <span className="text-slate-400 flex items-center gap-1"><Cpu className="w-3 h-3" />CPU</span>
                  <span>{formatCores(n.cpuUsedMilli)} / {n.cpuCapacityCores.toFixed(1)}c</span>
                </div>
                <div className={`h-2 rounded-full overflow-hidden ${dark ? 'bg-slate-800' : 'bg-slate-200'}`}>
                  <div className="h-full bg-gradient-to-r from-cyan-400 to-blue-500" style={{ width: `${cpuPct}%` }} />
                </div>
              </div>
              <div>
                <div className="flex justify-between font-mono mb-1">
                  <span className="text-slate-400">Memory</span>
                  <span>{formatMemoryMiB(n.memUsedMiB)} / {formatMemoryMiB(n.memCapacityMiB)}</span>
                </div>
                <div className={`h-2 rounded-full overflow-hidden ${dark ? 'bg-slate-800' : 'bg-slate-200'}`}>
                  <div className="h-full bg-gradient-to-r from-violet-400 to-fuchsia-500" style={{ width: `${memPct}%` }} />
                </div>
              </div>
            </div>

            <div className={`pt-3 border-t grid grid-cols-2 gap-2 text-[11px] font-mono text-slate-400 ${dark ? 'border-slate-800/70' : 'border-slate-200'}`}>
              <div>IP: <span className={dark ? 'text-slate-200' : 'text-slate-800'}>{n.internalIp || '—'}</span></div>
              <div>Pods: <span className={dark ? 'text-slate-200' : 'text-slate-800'}>{n.podsAllocated}/{n.podsCapacity}</span></div>
              <div className="truncate col-span-2">{n.kubeletVersion} • {n.containerRuntime}</div>
            </div>
          </div>
        )
      })}
    </div>
  )
}

export function EventsView({
  events,
  dark,
  onInspect,
}: {
  events: EventSummary[]
  dark: boolean
  onInspect: (res: InspectedResource) => void
}) {
  const [onlyWarn, setOnlyWarn] = useState(false)
  const list = onlyWarn ? events.filter((e) => e.type === 'Warning') : events

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className={`flex items-center gap-2 text-xs font-bold uppercase tracking-wider ${dark ? 'text-slate-300' : 'text-slate-700'}`}>
          <Radio className="w-4 h-4 text-cyan-500" />
          Cluster Event Log ({list.length})
        </div>
        <button
          onClick={() => setOnlyWarn((v) => !v)}
          className={`px-3 py-1.5 rounded-xl border text-xs font-semibold cursor-pointer ${
            onlyWarn
              ? 'bg-amber-500/20 border-amber-500/40 text-amber-400'
              : dark
                ? 'bg-[#0b1120] border-slate-800 text-slate-400'
                : 'bg-white border-slate-200 text-slate-600'
          }`}
        >
          Warnings Only
        </button>
      </div>

      <div className={`rounded-2xl border divide-y ${dark ? 'bg-[#0b1120]/85 border-slate-800/80 divide-slate-800/60' : 'bg-white border-slate-200 divide-slate-200 shadow-sm'}`}>
        {list.map((ev) => (
          <div
            key={ev.id}
            onClick={() => ev.involvedKind && ev.involvedName && onInspect({ kind: ev.involvedKind, namespace: ev.namespace, name: ev.involvedName })}
            className={`p-3.5 sm:p-4 cursor-pointer flex flex-col sm:flex-row sm:items-start justify-between gap-2 sm:gap-4 ${dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'}`}
          >
            <div className="space-y-1 min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <StatusBadge status={ev.type} />
                <span className="font-mono text-xs font-bold">{ev.reason}</span>
                <KindBadge kind={ev.involvedKind} />
                <span className={`font-mono text-xs break-all ${dark ? 'text-cyan-300' : 'text-cyan-700'}`}>{ev.involvedName}</span>
                <span className="font-mono text-[11px] text-slate-500">({ev.namespace})</span>
              </div>
              <p className={`text-xs break-words ${dark ? 'text-slate-300' : 'text-slate-600'}`}>{ev.message}</p>
            </div>
            <div className="shrink-0 flex sm:block items-center gap-2 sm:text-right font-mono text-xs text-slate-400">
              <div>{formatAge(ev.lastTimestamp)}</div>
              <div className="text-[10px] text-slate-500">x{ev.count || 1}</div>
            </div>
          </div>
        ))}
        {list.length === 0 && <div className="py-12 text-center text-xs text-slate-500">No events to display</div>}
      </div>
    </div>
  )
}
