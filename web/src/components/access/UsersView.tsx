import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  Edit3,
  FolderLock,
  Plus,
  RefreshCw,
  Shield,
  ShieldCheck,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react'
import { api } from '../../lib/api'
import type { NamespaceSummary, UserRecord, UserRole } from '../../types/k8s'

interface UsersViewProps {
  dark: boolean
  currentUser: string
  namespaces: NamespaceSummary[]
  persistentUsers: boolean
}

const ROLE_META: Record<UserRole, { label: string; desc: string; badge: string }> = {
  admin: {
    label: 'Cluster Admin',
    desc: 'Full access to all namespaces, nodes, cluster connections, chaos lab, and user management.',
    badge: 'bg-violet-500/15 text-violet-300 border-violet-500/35',
  },
  developer: {
    label: 'Developer (Namespace Editor)',
    desc: 'Read, deploy YAML, scale/restart workloads, edit secrets/configmaps, and open pod terminals within assigned namespaces.',
    badge: 'bg-cyan-500/15 text-cyan-300 border-cyan-500/35',
  },
  viewer: {
    label: 'Viewer (Read-Only)',
    desc: 'Read-only visibility (topology, workloads, logs, events) within assigned namespaces. No write or shell actions.',
    badge: 'bg-slate-500/15 text-slate-300 border-slate-500/35',
  },
}

export function UsersView({ dark, currentUser, namespaces, persistentUsers }: UsersViewProps) {
  const [users, setUsers] = useState<UserRecord[]>([])
  const [persistent, setPersistent] = useState(persistentUsers)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [feedback, setFeedback] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const [editingUsername, setEditingUsername] = useState<string | null>(null)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [role, setRole] = useState<UserRole>('developer')
  const [selectedNS, setSelectedNS] = useState<string[]>(['default'])
  const [customPattern, setCustomPattern] = useState('')

  const availableNSNames = useMemo(() => {
    const names = Array.from(new Set(namespaces.map((n) => n.name)))
    names.sort((a, b) => {
      const aSys = a.startsWith('kube-') || a === 'local-path-storage'
      const bSys = b.startsWith('kube-') || b === 'local-path-storage'
      if (aSys !== bSys) return aSys ? 1 : -1
      return a.localeCompare(b)
    })
    return names
  }, [namespaces])

  const loadUsers = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.listUsers()
      setUsers(res.users || [])
      setPersistent(Boolean(res.persistent))
    } catch (e) {
      setFeedback({ type: 'err', text: (e as Error).message })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    loadUsers()
  }, [loadUsers])

  const resetForm = () => {
    setEditingUsername(null)
    setUsername('')
    setPassword('')
    setRole('developer')
    const defaultPick = availableNSNames.find((n) => !n.startsWith('kube-')) || 'default'
    setSelectedNS([defaultPick])
    setCustomPattern('')
  }

  const startEdit = (u: UserRecord) => {
    setEditingUsername(u.username)
    setUsername(u.username)
    setPassword('')
    setRole(u.role)
    setSelectedNS(u.namespaces?.length ? u.namespaces : ['default'])
    setFeedback(null)
  }

  const toggleNamespace = (ns: string) => {
    setSelectedNS((prev) => {
      const clean = prev.filter((x) => x !== '*')
      if (clean.includes(ns)) {
        return clean.filter((x) => x !== ns)
      }
      return [...clean, ns]
    })
  }

  const addCustomPattern = () => {
    const val = customPattern.trim()
    if (!val) return
    setSelectedNS((prev) => {
      if (val === '*') return ['*']
      const clean = prev.filter((x) => x !== '*')
      return clean.includes(val) ? clean : [...clean, val]
    })
    setCustomPattern('')
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    const cleanUser = username.trim()
    if (!cleanUser) {
      setFeedback({ type: 'err', text: 'Username is required' })
      return
    }
    if (!editingUsername && !password.trim()) {
      setFeedback({ type: 'err', text: 'Initial password is required for new users' })
      return
    }
    const targetNS = role === 'admin' ? ['*'] : selectedNS
    if (role !== 'admin' && targetNS.length === 0) {
      setFeedback({ type: 'err', text: 'Select at least one namespace or pattern for non-admin users' })
      return
    }

    setBusy(true)
    setFeedback(null)
    try {
      const res = await api.upsertUser({
        username: cleanUser,
        password: password,
        role,
        namespaces: targetNS,
      })
      setUsers(res.users || [])
      setPersistent(Boolean(res.persistent))
      setFeedback({
        type: 'ok',
        text: editingUsername ? `Updated user "${cleanUser}" (${role})` : `Created user "${cleanUser}" (${role})`,
      })
      resetForm()
    } catch (err) {
      setFeedback({ type: 'err', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  const handleDelete = async (target: string) => {
    setBusy(true)
    setFeedback(null)
    try {
      const res = await api.deleteUser(target)
      setUsers(res.users || [])
      setFeedback({ type: 'ok', text: `Deleted user "${target}"` })
      if (editingUsername === target) resetForm()
    } catch (err) {
      setFeedback({ type: 'err', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  const cardClass = dark ? 'bg-[#0b1120] border-slate-800/90' : 'bg-white border-slate-200'
  const subCardClass = dark ? 'bg-[#080d1a] border-slate-800' : 'bg-slate-50 border-slate-200'
  const inputClass = dark
    ? 'bg-[#080d1a] border-slate-700 text-slate-100 placeholder:text-slate-500'
    : 'bg-white border-slate-300 text-slate-900 placeholder:text-slate-400'

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-extrabold flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-cyan-400" />
            Users &amp; Namespace RBAC
          </h2>
          <p className={`text-xs mt-0.5 ${dark ? 'text-slate-400' : 'text-slate-600'}`}>
            Bind Zetnix accounts to specific Kubernetes namespaces and roles (Admin, Developer, Viewer).
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium border ${
              persistent
                ? 'bg-emerald-500/12 text-emerald-300 border-emerald-500/30'
                : 'bg-amber-500/12 text-amber-300 border-amber-500/30'
            }`}
          >
            <FolderLock className="w-3.5 h-3.5" />
            {persistent ? 'Persistent users file active' : 'In-memory store (--users-file not set)'}
          </span>
          <button
            onClick={loadUsers}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-xs cursor-pointer transition-colors ${
              dark ? 'bg-[#0d1424] border-slate-700 hover:border-slate-500 text-slate-200' : 'bg-white border-slate-300 hover:border-slate-400 text-slate-700'
            }`}
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </button>
        </div>
      </div>

      {!persistent && (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-200 flex items-center gap-2">
          <AlertTriangle className="w-4 h-4 shrink-0 text-amber-400" />
          <span>
            Running without <code className="font-mono bg-black/30 px-1.5 py-0.5 rounded">--users-file</code> /{' '}
            <code className="font-mono bg-black/30 px-1.5 py-0.5 rounded">ZETNIX_USERS_FILE</code>. Users added here apply immediately for this session and reset on server restart.
          </span>
        </div>
      )}

      {feedback && (
        <div
          className={`rounded-xl border px-4 py-2.5 text-xs flex items-center gap-2 ${
            feedback.type === 'ok'
              ? 'bg-emerald-500/12 border-emerald-500/30 text-emerald-300'
              : 'bg-rose-500/12 border-rose-500/30 text-rose-300'
          }`}
        >
          {feedback.type === 'ok' ? <CheckCircle2 className="w-4 h-4 shrink-0" /> : <AlertTriangle className="w-4 h-4 shrink-0" />}
          <span>{feedback.text}</span>
        </div>
      )}

      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        {/* Users list */}
        <div className={`xl:col-span-7 rounded-2xl border overflow-hidden ${cardClass}`}>
          <div className={`px-4 py-3 border-b flex items-center justify-between ${dark ? 'border-slate-800 bg-[#0d1424]' : 'border-slate-200 bg-slate-50'}`}>
            <div className="flex items-center gap-2 text-xs font-bold uppercase tracking-wider">
              <Users className="w-4 h-4 text-cyan-400" />
              <span>Configured Accounts ({users.length})</span>
            </div>
            {editingUsername && (
              <button
                onClick={resetForm}
                className="text-xs text-cyan-400 hover:underline cursor-pointer"
              >
                + Switch to New User
              </button>
            )}
          </div>

          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className={`border-b text-[11px] uppercase tracking-wider whitespace-nowrap ${dark ? 'border-slate-800 text-slate-400' : 'border-slate-200 text-slate-500'}`}>
                  <th className="px-4 py-2.5 font-semibold">User</th>
                  <th className="px-4 py-2.5 font-semibold">Role</th>
                  <th className="px-4 py-2.5 font-semibold">Allowed Namespaces</th>
                  <th className="px-4 py-2.5 font-semibold text-right">Actions</th>
                </tr>
              </thead>
              <tbody className={`divide-y ${dark ? 'divide-slate-800/70' : 'divide-slate-100'}`}>
                {users.map((u) => {
                  const meta = ROLE_META[u.role] || ROLE_META.viewer
                  const isSelf = u.username.toLowerCase() === currentUser.toLowerCase()
                  return (
                    <tr key={u.username} className={dark ? 'hover:bg-slate-800/35' : 'hover:bg-slate-50'}>
                      <td className="px-4 py-3 font-mono font-semibold">
                        <div className="flex flex-wrap items-center gap-2">
                          <span>{u.username}</span>
                          {isSelf && (
                            <span className="px-1.5 py-0.5 rounded bg-cyan-500/15 text-cyan-300 border border-cyan-500/30 text-[10px] font-sans">
                              you
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium border ${meta.badge}`}>
                          <Shield className="w-3 h-3" />
                          {u.role}
                        </span>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {(u.namespaces || []).map((ns) => (
                            <span
                              key={ns}
                              className={`px-2 py-0.5 rounded-md font-mono text-[11px] border ${
                                ns === '*'
                                  ? 'bg-emerald-500/12 text-emerald-300 border-emerald-500/30'
                                  : dark
                                    ? 'bg-slate-900 text-slate-300 border-slate-700'
                                    : 'bg-slate-100 text-slate-700 border-slate-300'
                              }`}
                            >
                              {ns === '*' ? 'All Namespaces (*)' : ns}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="px-4 py-3 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            onClick={() => startEdit(u)}
                            className={`inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-[11px] cursor-pointer ${
                              dark ? 'border-slate-700 hover:border-cyan-500/50 text-slate-200' : 'border-slate-300 hover:border-cyan-500 text-slate-700'
                            }`}
                          >
                            <Edit3 className="w-3 h-3" />
                            Edit
                          </button>
                          <button
                            disabled={busy || isSelf}
                            onClick={() => handleDelete(u.username)}
                            title={isSelf ? 'Cannot delete active user' : 'Delete user'}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg border border-rose-500/30 text-rose-300 hover:bg-rose-500/10 text-[11px] disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed"
                          >
                            <Trash2 className="w-3 h-3" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
                {users.length === 0 && (
                  <tr>
                    <td colSpan={4} className="px-4 py-8 text-center text-slate-500">
                      {loading ? 'Loading user directory...' : 'No configured users'}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>

        {/* Create / Edit form */}
        <form onSubmit={handleSave} className={`xl:col-span-5 rounded-2xl border p-5 space-y-4 ${cardClass}`}>
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-bold flex items-center gap-2">
              <UserPlus className="w-4 h-4 text-cyan-400" />
              {editingUsername ? `Edit "${editingUsername}"` : 'Create User'}
            </h3>
            {editingUsername && (
              <button
                type="button"
                onClick={resetForm}
                className="text-xs text-slate-400 hover:text-slate-200 cursor-pointer"
              >
                Cancel
              </button>
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11px] uppercase tracking-wider font-semibold text-slate-400 mb-1">Username</label>
              <input
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                disabled={Boolean(editingUsername)}
                placeholder="e.g. dev-payments"
                className={`w-full rounded-xl border px-3 py-2 text-xs font-mono outline-none focus:border-cyan-500 disabled:opacity-60 ${inputClass}`}
              />
            </div>
            <div>
              <label className="block text-[11px] uppercase tracking-wider font-semibold text-slate-400 mb-1">
                Password {editingUsername ? '(optional)' : ''}
              </label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={editingUsername ? 'Leave blank to keep' : 'Strong password'}
                className={`w-full rounded-xl border px-3 py-2 text-xs font-mono outline-none focus:border-cyan-500 ${inputClass}`}
              />
            </div>
          </div>

          <div>
            <label className="block text-[11px] uppercase tracking-wider font-semibold text-slate-400 mb-1.5">Role</label>
            <div className="grid grid-cols-3 gap-2">
              {(['admin', 'developer', 'viewer'] as UserRole[]).map((r) => (
                <button
                  key={r}
                  type="button"
                  onClick={() => setRole(r)}
                  className={`px-3 py-2 rounded-xl border text-xs font-semibold capitalize cursor-pointer transition-colors ${
                    role === r
                      ? 'bg-cyan-500/18 border-cyan-500/50 text-cyan-300'
                      : dark
                        ? 'bg-[#080d1a] border-slate-800 text-slate-400 hover:text-slate-200'
                        : 'bg-slate-50 border-slate-200 text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {r}
                </button>
              ))}
            </div>
            <p className={`text-[11px] mt-1.5 ${dark ? 'text-slate-400' : 'text-slate-600'}`}>{ROLE_META[role].desc}</p>
          </div>

          {role === 'admin' ? (
            <div className={`rounded-xl border p-3 text-xs ${subCardClass}`}>
              <span className="font-semibold text-violet-300">Cluster Admin</span> automatically has access to all namespaces (<code className="font-mono">*</code>), nodes, cluster connections, and user RBAC.
            </div>
          ) : (
            <div className="space-y-2.5">
              <div className="flex items-center justify-between">
                <label className="text-[11px] uppercase tracking-wider font-semibold text-slate-400">
                  Permitted Namespaces ({selectedNS.length})
                </label>
                <button
                  type="button"
                  onClick={() => setSelectedNS(selectedNS.includes('*') ? [] : ['*'])}
                  className={`text-[11px] px-2 py-0.5 rounded-lg border cursor-pointer ${
                    selectedNS.includes('*')
                      ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300'
                      : dark
                        ? 'border-slate-700 text-slate-400 hover:text-slate-200'
                        : 'border-slate-300 text-slate-600'
                  }`}
                >
                  {selectedNS.includes('*') ? 'Using All (*)' : 'Grant All (*)'}
                </button>
              </div>

              <div className={`rounded-xl border p-2.5 max-h-40 overflow-y-auto flex flex-wrap gap-1.5 ${subCardClass}`}>
                {availableNSNames.map((ns) => {
                  const checked = selectedNS.includes('*') || selectedNS.includes(ns)
                  return (
                    <button
                      key={ns}
                      type="button"
                      onClick={() => toggleNamespace(ns)}
                      className={`px-2.5 py-1 rounded-lg border font-mono text-[11px] cursor-pointer transition-colors ${
                        checked
                          ? 'bg-cyan-500/20 border-cyan-500/45 text-cyan-200'
                          : dark
                            ? 'bg-[#0b1120] border-slate-800 text-slate-400 hover:border-slate-600'
                            : 'bg-white border-slate-200 text-slate-600 hover:border-slate-400'
                      }`}
                    >
                      {checked ? '✓ ' : ''}
                      {ns}
                    </button>
                  )
                })}
                {selectedNS
                  .filter((p) => p !== '*' && !availableNSNames.includes(p))
                  .map((pattern) => (
                    <button
                      key={pattern}
                      type="button"
                      onClick={() => toggleNamespace(pattern)}
                      className="px-2.5 py-1 rounded-lg border font-mono text-[11px] bg-violet-500/20 border-violet-500/45 text-violet-200 cursor-pointer"
                    >
                      ✓ {pattern}
                    </button>
                  ))}
              </div>

              <div className="flex gap-2">
                <input
                  value={customPattern}
                  onChange={(e) => setCustomPattern(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      addCustomPattern()
                    }
                  }}
                  placeholder="Add namespace or wildcard (e.g. team-*)"
                  className={`flex-1 rounded-xl border px-3 py-1.5 text-xs font-mono outline-none focus:border-cyan-500 ${inputClass}`}
                />
                <button
                  type="button"
                  onClick={addCustomPattern}
                  className={`inline-flex items-center gap-1 px-3 py-1.5 rounded-xl border text-xs font-semibold cursor-pointer ${
                    dark ? 'bg-[#0d1424] border-slate-700 hover:border-cyan-500/50 text-slate-200' : 'bg-white border-slate-300 text-slate-700'
                  }`}
                >
                  <Plus className="w-3.5 h-3.5" />
                  Add
                </button>
              </div>
            </div>
          )}

          <button
            type="submit"
            disabled={busy}
            className="w-full py-2.5 rounded-xl bg-gradient-to-r from-cyan-500 to-teal-500 hover:from-cyan-400 hover:to-teal-400 text-slate-950 font-bold text-xs cursor-pointer disabled:opacity-50 transition-all"
          >
            {busy ? 'Saving...' : editingUsername ? 'Update User & Permissions' : 'Create User'}
          </button>
        </form>
      </div>
    </div>
  )
}
