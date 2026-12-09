import { useEffect, useState, type FormEvent } from "react"
import {
  BadgeCheck,
  Clock3,
  Download,
  HardDrive,
  LoaderCircle,
  Mail,
  Mic2,
  Save,
  ShoppingBag,
  Video,
} from "lucide-react"
import { apiFetch, fetchApiData, formatDate, OutputVideo, VoiceOption } from "./shared"
import type { AuthUser } from "./AuthPage"

interface AccountSummary {
  balance: {
    tokensAvailable: number
    tokensReserved: number
    tokensTotal: number
  }
  videosCreated: number
  defaultStorageDays: number
}

interface BillingTransaction {
  id: number
  orderCode?: number
  type: string
  productId?: string
  description: string
  amount: number
  tokens: number
  status: string
  createdAt: string
}

type BillingSection = "packages" | "storage"

function initials(displayName: string) {
  return displayName.trim().split(/\s+/).map(part => part[0]).slice(-2).join("").toUpperCase() || "A"
}

function currency(amount: number) {
  return `${new Intl.NumberFormat("vi-VN").format(amount)}đ`
}

function packageLabel(transaction: BillingTransaction) {
  if (transaction.type === "video_package") return transaction.description
  if (transaction.type === "storage_renewal") return "Gia hạn lưu trữ · 30 ngày"
  if (transaction.type === "video_usage") return transaction.description
  return transaction.description || transaction.type
}

function statusLabel(status: string) {
  switch (status) {
    case "paid": return "Đã thanh toán"
    case "granted": return "Được cấp (dev)"
    case "pending": return "Đang chờ"
    case "cancelled": return "Đã hủy"
    case "expired": return "Hết hạn"
    case "failed": return "Thất bại"
    default: return status
  }
}

function downloadTransactions(transactions: BillingTransaction[]) {
  const rows = [
    ["Mã giao dịch", "Ngày", "Nội dung", "Số tiền (VND)", "Token", "Trạng thái"],
    ...transactions.map(transaction => [
      transaction.orderCode ? `AD-${transaction.orderCode}` : `AD-${transaction.id}`,
      new Date(transaction.createdAt).toLocaleString("vi-VN"),
      packageLabel(transaction),
      transaction.amount.toString(),
      transaction.tokens.toString(),
      statusLabel(transaction.status),
    ]),
  ]
  const csv = `\uFEFF${rows.map(row => row.map(value => `"${value.replace(/"/g, '""')}"`).join(",")).join("\r\n")}`
  const url = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }))
  const link = document.createElement("a")
  link.href = url
  link.download = "adsvideo-giao-dich.csv"
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export default function AccountPage({
  user,
  onUserUpdated,
  onNavigateToBilling,
}: {
  user: AuthUser
  onUserUpdated: (user: AuthUser) => void
  onNavigateToBilling: (section: BillingSection) => void
}) {
  const [displayName, setDisplayName] = useState(user.displayName)
  const [brandName, setBrandName] = useState(user.brandName)
  const [notificationEmail, setNotificationEmail] = useState(user.notificationEmail)
  const [summary, setSummary] = useState<AccountSummary | null>(null)
  const [transactions, setTransactions] = useState<BillingTransaction[]>([])
  const [videos, setVideos] = useState<OutputVideo[]>([])
  const [customVoiceCount, setCustomVoiceCount] = useState<number | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")
  const [voiceError, setVoiceError] = useState("")
  const [success, setSuccess] = useState("")

  useEffect(() => {
    setDisplayName(user.displayName)
    setBrandName(user.brandName)
    setNotificationEmail(user.notificationEmail)
  }, [user])

  useEffect(() => {
    let active = true
    const loadAccountData = async () => {
      setLoading(true)
      setError("")
      const results = await Promise.allSettled([
        fetchApiData<AccountSummary>("/api/billing/summary"),
        fetchApiData<BillingTransaction[]>("/api/billing/transactions"),
        fetchApiData<OutputVideo[]>("/api/videos"),
        fetchApiData<VoiceOption[]>("/api/tts/voices"),
      ])
      if (!active) return

      const [summaryResult, transactionsResult, videosResult, voicesResult] = results
      const failedResult = [summaryResult, transactionsResult, videosResult]
        .find(result => result.status === "rejected")
      if (failedResult?.status === "rejected") {
        setError(failedResult.reason instanceof Error
          ? failedResult.reason.message
          : "Không thể tải thông tin tài khoản.")
        setLoading(false)
        return
      }

      if (summaryResult.status === "fulfilled") setSummary(summaryResult.value)
      if (transactionsResult.status === "fulfilled") setTransactions(transactionsResult.value ?? [])
      if (videosResult.status === "fulfilled") setVideos(videosResult.value ?? [])
      if (voicesResult.status === "fulfilled") {
        setCustomVoiceCount(voicesResult.value.filter(voice => voice.id.startsWith("custom-")).length)
        setVoiceError("")
      } else {
        setCustomVoiceCount(null)
        setVoiceError("Không thể tải số giọng cá nhân đã lưu.")
      }
      setLoading(false)
    }
    void loadAccountData()
    return () => {
      active = false
    }
  }, [])

  async function saveProfile(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setSaving(true)
    setError("")
    setSuccess("")
    try {
      const response = await apiFetch("/api/auth/profile", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ displayName, brandName, notificationEmail }),
      })
      const payload = await response.json() as { data?: AuthUser; error?: string }
      if (!response.ok || !payload.data) {
        throw new Error(payload.error ?? "Không thể lưu thông tin tài khoản.")
      }
      onUserUpdated(payload.data)
      setSuccess("Thông tin tài khoản đã được lưu.")
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Không thể lưu thông tin tài khoản.")
    } finally {
      setSaving(false)
    }
  }

  const recentTransactions = transactions.slice(0, 5)

  return (
    <div className="account-page space-y-5 pb-8">
      <header>
        <h1 className="font-['Be Vietnam Pro'] text-2xl font-black text-slate-800">Tài khoản</h1>
        <p className="mt-1 text-sm text-slate-500">Thông tin shop, gói sử dụng và lịch sử giao dịch.</p>
      </header>

      {(error || success) && (
        <p
          role={error ? "alert" : "status"}
          className={`rounded-lg border px-4 py-3 text-sm ${error ? "border-red-200 bg-red-50 text-red-700" : "border-emerald-200 bg-emerald-50 text-emerald-800"}`}
        >
          {error || success}
        </p>
      )}

      <div className="grid gap-4 lg:grid-cols-[1.05fr_1fr]">
        <section className="account-panel rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
          <div className="mb-5 flex items-center gap-4 border-b border-slate-100 pb-5">
            <div className="flex size-14 shrink-0 items-center justify-center rounded-xl bg-red-50 text-lg font-black text-[#C92327]">
              {initials(user.displayName)}
            </div>
            <div className="min-w-0">
              <h2 className="truncate text-base font-bold text-slate-800">{user.displayName}</h2>
              <p className="mt-1 truncate text-xs text-slate-500">{user.email}</p>
              <span className="mt-1 inline-flex items-center gap-1 rounded bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-500">
                <BadgeCheck size={11} aria-hidden="true" />
                Tài khoản AdsVideo
              </span>
            </div>
          </div>

          <form className="space-y-3.5" onSubmit={saveProfile}>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block">
                <span className="mb-1.5 block text-xs font-semibold text-slate-600">Tên hiển thị</span>
                <input
                  required
                  maxLength={80}
                  autoComplete="name"
                  value={displayName}
                  onChange={event => setDisplayName(event.target.value)}
                  className="account-input w-full rounded-lg border border-slate-200 bg-white px-3 py-2.5 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                />
              </label>
              <label className="block">
                <span className="mb-1.5 block text-xs font-semibold text-slate-600">Tên thương hiệu</span>
                <input
                  required
                  maxLength={80}
                  value={brandName}
                  onChange={event => setBrandName(event.target.value)}
                  className="account-input w-full rounded-lg border border-slate-200 bg-white px-3 py-2.5 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                />
              </label>
            </div>
            <label className="block">
              <span className="mb-1.5 flex items-center gap-1.5 text-xs font-semibold text-slate-600">
                <Mail size={13} aria-hidden="true" />
                Email nhận thông báo
              </span>
              <input
                type="email"
                autoComplete="email"
                value={notificationEmail}
                onChange={event => setNotificationEmail(event.target.value)}
                placeholder="Nhập email của bạn"
                className="account-input w-full rounded-lg border border-slate-200 bg-white px-3 py-2.5 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
              />
            </label>
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-2 rounded-lg bg-[#C92327] px-4 py-2.5 text-xs font-bold text-white transition hover:bg-[#a91d21] disabled:cursor-not-allowed disabled:opacity-60"
            >
              {saving ? <LoaderCircle size={15} className="animate-spin" /> : <Save size={15} />}
              Lưu thông tin
            </button>
          </form>
        </section>

        <section className="account-panel rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
          <div className="flex items-start justify-between gap-3">
            <div>
              <h2 className="text-sm font-bold text-slate-800">Gói sử dụng</h2>
              <p className="mt-4 flex items-baseline gap-1.5">
                <span className="font-['Be Vietnam Pro'] text-2xl font-black text-slate-800">
                  {loading ? "…" : summary?.balance.tokensAvailable ?? 0}
                </span>
                <span className="text-xs font-semibold text-slate-600">token còn lại</span>
              </p>
            </div>
            <span className="rounded-md bg-red-50 px-2 py-1 text-[10px] font-bold text-[#C92327]">Gói video</span>
          </div>
          <p className="mt-3 text-xs leading-relaxed text-slate-500">
            Bạn đã tạo {loading ? "…" : summary?.videosCreated ?? 0} video. Kết quả được giữ tạm thời{" "}
            {summary?.defaultStorageDays ?? 15} ngày, có thể mua gói lưu lâu hơn.
          </p>
          <div className="mt-4 flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => onNavigateToBilling("packages")}
              className="inline-flex items-center gap-2 rounded-lg bg-[#C92327] px-3.5 py-2.5 text-xs font-bold text-white transition hover:bg-[#a91d21]"
            >
              <ShoppingBag size={14} aria-hidden="true" />
              Mua thêm video
            </button>
            <button
              type="button"
              onClick={() => onNavigateToBilling("storage")}
              className="account-secondary inline-flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-3.5 py-2.5 text-xs font-semibold text-slate-700 transition hover:border-[#C92327] hover:text-[#C92327]"
            >
              <HardDrive size={14} aria-hidden="true" />
              Lưu trữ
            </button>
          </div>
          <div className="mt-4 divide-y divide-slate-100 border-t border-slate-100 pt-2">
            <div className="flex items-center justify-between py-2.5 text-xs">
              <span className="inline-flex items-center gap-2 text-slate-500"><Mic2 size={14} /> Giọng cá nhân đã lưu</span>
              <span className="font-bold text-slate-800">{voiceError ? "—" : customVoiceCount ?? (loading ? "…" : 0)}</span>
            </div>
            <div className="flex items-center justify-between py-2.5 text-xs">
              <span className="inline-flex items-center gap-2 text-slate-500"><Video size={14} /> Video đang được giữ</span>
              <span className="font-bold text-slate-800">{loading ? "…" : videos.length}</span>
            </div>
            {Boolean(summary?.balance.tokensReserved) && (
              <div className="flex items-center justify-between py-2.5 text-xs">
                <span className="inline-flex items-center gap-2 text-slate-500"><Clock3 size={14} /> Token đang giữ</span>
                <span className="font-bold text-slate-800">{summary?.balance.tokensReserved}</span>
              </div>
            )}
          </div>
        </section>
      </div>

      <section className="account-panel overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
          <h2 className="text-sm font-bold text-slate-800">Giao dịch gần đây</h2>
          <button
            type="button"
            onClick={() => downloadTransactions(transactions)}
            disabled={transactions.length === 0}
            className="account-secondary inline-flex items-center gap-2 rounded-lg border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-600 transition hover:border-[#C92327] hover:text-[#C92327] disabled:cursor-not-allowed disabled:opacity-40"
          >
            <Download size={14} aria-hidden="true" />
            Tải giao dịch CSV
          </button>
        </div>
        {loading ? (
          <div className="flex items-center justify-center gap-2 px-5 py-10 text-sm text-slate-500">
            <LoaderCircle size={16} className="animate-spin" /> Đang tải giao dịch…
          </div>
        ) : recentTransactions.length === 0 ? (
          <p className="px-5 py-10 text-center text-sm text-slate-500">Chưa có giao dịch nào.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[650px] text-left text-xs">
              <thead className="account-table-head bg-slate-50 text-slate-500">
                <tr>
                  <th className="px-4 py-3 font-semibold">Mã giao dịch</th>
                  <th className="px-4 py-3 font-semibold">Ngày</th>
                  <th className="px-4 py-3 font-semibold">Gói / nội dung</th>
                  <th className="px-4 py-3 font-semibold">Số tiền</th>
                  <th className="px-4 py-3 font-semibold">Trạng thái</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {recentTransactions.map(transaction => (
                  <tr key={transaction.id}>
                    <td className="px-4 py-3 font-semibold text-slate-800">
                      {transaction.orderCode ? `AD-${transaction.orderCode}` : `AD-${String(transaction.id).padStart(5, "0")}`}
                    </td>
                    <td className="px-4 py-3 text-slate-500">{formatDate(transaction.createdAt)}</td>
                    <td className="px-4 py-3 text-slate-700">{packageLabel(transaction)}</td>
                    <td className="px-4 py-3 font-medium text-slate-700">
                      {transaction.amount > 0 ? currency(transaction.amount) : transaction.tokens ? `${transaction.tokens} token` : "—"}
                    </td>
                    <td className="px-4 py-3">
                      <span className={`inline-flex rounded-full px-2 py-1 text-[10px] font-bold ${transaction.status === "paid" ? "bg-emerald-50 text-emerald-700" : transaction.status === "pending" ? "bg-amber-50 text-amber-800" : "bg-slate-100 text-slate-600"}`}>
                        {statusLabel(transaction.status)}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  )
}
