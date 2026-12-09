import { useCallback, useEffect, useState } from "react"
import {
  ArrowUpRight,
  Check,
  Clock3,
  CreditCard,
  Film,
  HardDrive,
  History,
  LoaderCircle,
  RefreshCw,
  X,
  Wallet,
} from "lucide-react"
import { API_BASE, apiFetch, fetchApiData, formatDate, OutputVideo } from "./shared"
import { QRCodeSVG } from "qrcode.react"

interface VideoPackage {
  id: string
  name: string
  videos: number
  tokens: number
  amount: number
}

interface BillingSummary {
  balance: {
    tokensAvailable: number
    tokensReserved: number
    tokensTotal: number
  }
  videoPackages: VideoPackage[]
  storageExtensionDays: number
  storageExtensionPrice: number
  defaultStorageDays: number
  paymentConfigured: boolean
}

interface BillingTransaction {
  id: number
  orderCode?: number
  type: string
  productId?: string
  description: string
  amount: number
  tokens: number
  videoId?: string
  status: string
  createdAt: string
}

interface BillingOrder {
  orderCode: number
  checkoutUrl: string
  status: string
  type?: string
  description?: string
  amount?: number
  tokens?: number
  videoId?: string
  bankBin?: string
  accountName?: string
  accountNumber?: string
  qrCode?: string
  customerName?: string
  expiresAt?: string
  tokensAfterPurchase?: number
}

type BillingSection = "packages" | "storage" | "history"

const SECTIONS: { id: BillingSection; label: string; icon: typeof Film }[] = [
  { id: "packages", label: "Mua video", icon: Film },
  { id: "storage", label: "Lưu trữ", icon: HardDrive },
  { id: "history", label: "Giao dịch", icon: History },
]

function formatCurrency(amount: number) {
  return `${new Intl.NumberFormat("vi-VN").format(amount)}đ`
}

function transactionStatus(status: string) {
  switch (status) {
    case "paid": return "Thành công"
    case "granted": return "Được cấp (dev)"
    case "pending": return "Đang chờ thanh toán"
    case "cancelled": return "Đã hủy"
    case "expired": return "Hết hạn"
    case "failed": return "Thất bại"
    default: return status
  }
}

function isExpired(video: OutputVideo) {
  return Boolean(video.expiresAt && new Date(video.expiresAt).getTime() <= Date.now())
}

export default function BillingPage({
  initialVideoId,
  initialSection,
  onBalanceChange,
}: {
  initialVideoId?: string
  initialSection?: BillingSection
  onBalanceChange?: (balance: BillingSummary["balance"]) => void
}) {
  const [section, setSection] = useState<BillingSection>(initialVideoId ? "storage" : initialSection ?? "packages")
  const [summary, setSummary] = useState<BillingSummary | null>(null)
  const [transactions, setTransactions] = useState<BillingTransaction[]>([])
  const [videos, setVideos] = useState<OutputVideo[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [workingId, setWorkingId] = useState("")
  const [notice, setNotice] = useState("")
  const [paymentOrder, setPaymentOrder] = useState<BillingOrder | null>(null)
  const [paymentModalOpen, setPaymentModalOpen] = useState(false)
  const [checkingPayment, setCheckingPayment] = useState(false)

  const loadData = useCallback(async () => {
    setError("")
    const [nextSummary, nextTransactions, nextVideos] = await Promise.all([
      fetchApiData<BillingSummary>("/api/billing/summary"),
      fetchApiData<BillingTransaction[]>("/api/billing/transactions"),
      fetchApiData<OutputVideo[]>("/api/videos"),
    ])
    setSummary(nextSummary)
    setTransactions(nextTransactions ?? [])
    setVideos(nextVideos ?? [])
    onBalanceChange?.(nextSummary.balance)
  }, [onBalanceChange])

  useEffect(() => {
    let active = true
    setLoading(true)
    loadData()
      .catch(failure => {
        if (active) setError(failure instanceof Error ? failure.message : "Không thể tải thông tin thanh toán.")
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [loadData])

  const refreshOrder = useCallback(async (orderCode: string) => {
    const response = await apiFetch(`/api/billing/orders/${encodeURIComponent(orderCode)}/refresh`, {
      method: "POST",
    })
    if (!response.ok) throw new Error((await response.text()) || "Không thể cập nhật trạng thái giao dịch.")
    const payload = await response.json() as { data?: BillingOrder }
    if (!payload.data) throw new Error("Phản hồi giao dịch không hợp lệ.")
    return payload.data
  }, [])

  const updatePaymentStatus = useCallback(async (orderCode: number) => {
    setCheckingPayment(true)
    setError("")
    try {
      const latest = await refreshOrder(String(orderCode))
      setPaymentOrder(previous => previous?.orderCode === orderCode
        ? { ...previous, ...latest, tokensAfterPurchase: previous.tokensAfterPurchase }
        : previous)
      if (latest.status === "paid") {
        setNotice("Thanh toán thành công. Giao dịch đã được xác nhận và token được cộng tự động.")
        await loadData()
      } else if (latest.status === "cancelled" || latest.status === "expired" || latest.status === "failed") {
        setNotice(`Giao dịch ${transactionStatus(latest.status).toLowerCase()}.`)
        await loadData()
      }
      return latest
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Không thể kiểm tra trạng thái thanh toán.")
      return null
    } finally {
      setCheckingPayment(false)
    }
  }, [loadData, refreshOrder])

  useEffect(() => {
    if (!paymentOrder || paymentOrder.status !== "pending") return
    let active = true
    let timer = 0
    const poll = async () => {
      try {
        const latest = await refreshOrder(String(paymentOrder.orderCode))
        if (!active) return
        setPaymentOrder(previous => previous?.orderCode === latest.orderCode
          ? { ...previous, ...latest, tokensAfterPurchase: previous.tokensAfterPurchase }
          : previous)
        if (latest.status === "paid") {
          setNotice("Thanh toán thành công. Giao dịch đã được xác nhận và token được cộng tự động.")
          await loadData()
          return
        }
        if (latest.status !== "pending") {
          setNotice(`Giao dịch ${transactionStatus(latest.status).toLowerCase()}.`)
          await loadData()
          return
        }
      } catch (failure) {
        if (active) setError(failure instanceof Error ? failure.message : "Không thể kiểm tra trạng thái thanh toán.")
      }
      if (active) timer = window.setTimeout(poll, 5000)
    }
    timer = window.setTimeout(poll, 5000)
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [loadData, paymentOrder?.orderCode, paymentOrder?.status, refreshOrder])

  useEffect(() => {
    const orderCode = new URLSearchParams(window.location.search).get("orderCode")
    if (!orderCode || !/^\d+$/.test(orderCode)) return

    let active = true
    let attempts = 0
    let timer = 0
    setSection("history")
    setNotice("Đang xác nhận kết quả thanh toán…")

    const check = async () => {
      try {
        const order = await refreshOrder(orderCode)
        if (!active) return
        if (order.status === "paid") {
          setNotice("Thanh toán thành công. Số dư đã được cập nhật.")
          await loadData()
          return
        }
        if (order.status !== "pending" || attempts >= 9) {
          setNotice(order.status === "pending"
            ? "Giao dịch vẫn đang chờ xác nhận. Lịch sử sẽ tự cập nhật sau."
            : `Giao dịch ${transactionStatus(order.status).toLowerCase()}.`)
          await loadData()
          return
        }
        attempts += 1
        timer = window.setTimeout(check, 2500)
      } catch (failure) {
        if (active) setError(failure instanceof Error ? failure.message : "Không thể xác nhận thanh toán.")
      }
    }
    void check()
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [loadData, refreshOrder])

  async function startCheckout(path: string, body: Record<string, string>, id: string) {
    if (!summary?.paymentConfigured || workingId) return
    setWorkingId(id)
    setError("")
    setNotice("")
    try {
      const response = await apiFetch(path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      })
      if (!response.ok) throw new Error((await response.text()) || "Không thể tạo thanh toán.")
      const payload = await response.json() as { data?: BillingOrder }
      if (!payload.data?.checkoutUrl || !payload.data.qrCode || !payload.data.accountNumber) {
        throw new Error("PayOS không trả về đầy đủ mã QR và thông tin chuyển khoản.")
      }
      const order = payload.data
      setPaymentOrder({
        ...order,
        tokensAfterPurchase: order.type === "video_package"
          ? (summary?.balance.tokensAvailable ?? 0) + (order.tokens ?? 0)
          : undefined,
      })
      setPaymentModalOpen(true)
      setWorkingId("")
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Không thể khởi tạo thanh toán.")
      setWorkingId("")
    }
  }

  async function refreshHistory() {
    setLoading(true)
    try {
      await loadData()
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Không thể tải giao dịch.")
    } finally {
      setLoading(false)
    }
  }

  async function resumePayment(orderCode: number) {
    setError("")
    try {
      const response = await apiFetch(`/api/billing/orders/${encodeURIComponent(String(orderCode))}`)
      if (!response.ok) throw new Error((await response.text()) || "Không thể mở lại đơn hàng.")
      const payload = await response.json() as { data?: BillingOrder }
      if (!payload.data) throw new Error("Thông tin đơn hàng không hợp lệ.")
      const order = payload.data
      setPaymentOrder({
        ...order,
        tokensAfterPurchase: order.type === "video_package"
          ? (summary?.balance.tokensAvailable ?? 0) + (order.tokens ?? 0)
          : undefined,
      })
      setPaymentModalOpen(true)
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Không thể mở lại đơn hàng.")
    }
  }

  return (
    <div className="billing-page space-y-6 pb-8">
      <section className="billing-hero flex flex-wrap items-center justify-between gap-5 rounded-2xl border border-red-100 bg-gradient-to-r from-white via-white to-red-50 p-6 shadow-sm">
        <div>
          <p className="mb-1 inline-flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-[#C92327]">
            <Wallet size={15} aria-hidden="true" />
            Tài khoản AdsVideo
          </p>
          <h1 className="font-['Be Vietnam Pro'] text-2xl font-black text-slate-800">Mua video & lưu trữ</h1>
          <p className="mt-2 max-w-xl text-sm text-slate-500">
            Mỗi video xuất thành công sử dụng 1 token. Video được lưu trong {summary?.defaultStorageDays ?? 15} ngày.
          </p>
        </div>
        <div className="billing-balance rounded-xl border border-red-100 bg-white px-5 py-3">
          <p className="text-xs font-semibold text-slate-500">Token khả dụng</p>
          <p className="mt-1 text-2xl font-black text-[#C92327]">
            {loading ? "…" : summary?.balance.tokensAvailable ?? 0}
          </p>
          {Boolean(summary?.balance.tokensReserved) && (
            <p className="mt-1 text-[11px] text-slate-500">
              {summary?.balance.tokensReserved} token đang giữ cho tác vụ
            </p>
          )}
        </div>
      </section>

      <nav className="billing-tabs flex flex-wrap gap-2" aria-label="Danh mục thanh toán">
        {SECTIONS.map(item => {
          const Icon = item.icon
          const active = section === item.id
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => setSection(item.id)}
              aria-current={active ? "page" : undefined}
              className={`inline-flex items-center gap-2 rounded-lg border px-4 py-2.5 text-sm font-semibold transition ${
                active
                  ? "border-[#C92327] bg-[#C92327] text-white shadow-sm"
                  : "billing-tab-idle border-slate-200 bg-white text-slate-600 hover:border-red-200 hover:text-[#C92327]"
              }`}
            >
              <Icon size={16} aria-hidden="true" />
              {item.label}
            </button>
          )
        })}
        <button
          type="button"
          onClick={refreshHistory}
          disabled={loading}
          className="billing-tab-idle ml-auto inline-flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 py-2.5 text-sm font-semibold text-slate-600 hover:text-[#C92327] disabled:opacity-50"
        >
          <RefreshCw size={15} className={loading ? "animate-spin" : ""} aria-hidden="true" />
          Làm mới
        </button>
      </nav>

      {error && <p role="alert" className="rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p role="status" className="rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800">{notice}</p>}
      {paymentOrder && !paymentModalOpen && paymentOrder.status === "pending" && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm">
          <span>Đơn hàng #{paymentOrder.orderCode} đang chờ thanh toán.</span>
          <button
            type="button"
            onClick={() => setPaymentModalOpen(true)}
            className="font-bold text-[#C92327] hover:underline"
          >
            Mở lại mã QR
          </button>
        </div>
      )}
      {!summary?.paymentConfigured && !loading && (
        <p className="rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          Thanh toán chưa được cấu hình. Vui lòng liên hệ quản trị viên.
        </p>
      )}

      {section === "packages" && (
        <section>
          <div className="mb-4">
            <h2 className="text-lg font-bold text-slate-800">Chọn gói video</h2>
            <p className="mt-1 text-sm text-slate-500">Thanh toán an toàn qua PayOS. Token được cộng sau khi xác nhận giao dịch.</p>
          </div>
          <div className="grid gap-4 md:grid-cols-3">
            {(summary?.videoPackages ?? []).map((item, index) => (
              <article key={item.id} className={`billing-package relative flex flex-col rounded-2xl border bg-white p-5 shadow-sm ${index === 1 ? "border-red-300 ring-1 ring-red-100" : "border-slate-200"}`}>
                {index === 1 && <span className="absolute -top-3 right-4 rounded-full bg-[#C92327] px-3 py-1 text-[10px] font-bold uppercase tracking-wider text-white">Phổ biến</span>}
                <p className="text-sm font-semibold text-slate-500">{item.name}</p>
                <h3 className="mt-2 font-['Be Vietnam Pro'] text-3xl font-black text-slate-800">{item.videos}<span className="ml-1 text-base font-semibold text-slate-500">video</span></h3>
                <p className="mt-1 text-sm text-slate-500">{item.tokens} token · 1 token / video</p>
                <p className="mt-5 text-2xl font-black text-[#C92327]">{formatCurrency(item.amount)}</p>
                <button
                  type="button"
                  disabled={Boolean(workingId) || !summary?.paymentConfigured}
                  onClick={() => void startCheckout("/api/billing/checkout", { packageId: item.id }, item.id)}
                  className="mt-5 inline-flex w-full items-center justify-center gap-2 rounded-lg bg-[#C92327] px-4 py-3 text-sm font-bold text-white transition hover:bg-[#a91d21] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  {workingId === item.id ? <LoaderCircle size={16} className="animate-spin" /> : <CreditCard size={16} />}
                  Mua gói
                  <ArrowUpRight size={15} />
                </button>
              </article>
            ))}
          </div>
        </section>
      )}

      {section === "storage" && (
        <section className="billing-panel rounded-2xl border border-slate-200 bg-white p-5 shadow-sm">
          <div className="mb-5">
            <h2 className="text-lg font-bold text-slate-800">Gia hạn thời gian lưu</h2>
            <p className="mt-1 text-sm text-slate-500">
              Gia hạn riêng từng video thêm {summary?.storageExtensionDays ?? 30} ngày với giá {formatCurrency(summary?.storageExtensionPrice ?? 50000)}.
            </p>
          </div>
          {videos.length === 0 ? (
            <p className="rounded-xl border border-dashed border-slate-300 px-5 py-10 text-center text-sm text-slate-500">Chưa có video nào trong kho lưu trữ.</p>
          ) : (
            <div className="divide-y divide-slate-100">
              {videos.map(video => {
                const expired = isExpired(video)
                const highlighted = initialVideoId === video.id
                const pending = transactions.some(transaction =>
                  transaction.type === "storage_renewal" &&
                  transaction.status === "pending" &&
                  transaction.videoId === video.id &&
                  Number.isFinite(new Date(transaction.createdAt).getTime()) &&
                  Date.now() - new Date(transaction.createdAt).getTime() < 30 * 60 * 1000
                )
                return (
                  <div key={video.id} className={`billing-video-row flex flex-wrap items-center gap-4 py-4 ${highlighted ? "rounded-lg bg-red-50 px-3" : ""}`}>
                    <video
                      src={`${API_BASE}${video.url}`}
                      crossOrigin="use-credentials"
                      muted
                      playsInline
                      preload="metadata"
                      className="size-20 rounded-lg bg-slate-100 object-cover"
                    />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-bold text-slate-800">{video.title || video.filename}</p>
                      <p className="mt-1 text-xs text-slate-500">{video.filename}</p>
                      <p className={`mt-1 inline-flex items-center gap-1 text-xs ${expired ? "text-red-600" : "text-slate-500"}`}>
                        <Clock3 size={12} aria-hidden="true" />
                        {expired ? "Đã hết hạn" : `Hết hạn: ${video.expiresAt ? formatDate(video.expiresAt) : "—"}`}
                      </p>
                    </div>
                    <button
                      type="button"
                      disabled={expired || pending || Boolean(workingId) || !summary?.paymentConfigured}
                      onClick={() => void startCheckout("/api/billing/storage/checkout", { videoId: video.id }, video.id)}
                      className="storage-renew-button inline-flex items-center justify-center gap-2 rounded-lg border border-[#C92327] px-4 py-2.5 text-sm font-semibold text-[#C92327] transition hover:bg-[#A91D21] hover:text-white disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      {workingId === video.id ? <LoaderCircle size={15} className="animate-spin" /> : <HardDrive size={15} />}
                      {pending ? "Đang thanh toán" : "Gia hạn 30 ngày"}
                    </button>
                  </div>
                )
              })}
            </div>
          )}
        </section>
      )}

      {section === "history" && (
        <section className="billing-panel overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
          <div className="border-b border-slate-100 px-5 py-4">
            <h2 className="text-lg font-bold text-slate-800">Lịch sử giao dịch</h2>
            <p className="mt-1 text-sm text-slate-500">Hiển thị tối đa 200 giao dịch gần nhất.</p>
          </div>
          {transactions.length === 0 ? (
            <div className="px-5 py-12 text-center text-sm text-slate-500">Chưa có giao dịch nào.</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[700px] text-left text-sm">
                <thead className="billing-table-head bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
                  <tr>
                    <th className="px-5 py-3 font-semibold">Giao dịch</th>
                    <th className="px-5 py-3 font-semibold">Ngày</th>
                    <th className="px-5 py-3 font-semibold">Số tiền</th>
                    <th className="px-5 py-3 font-semibold">Token</th>
                    <th className="px-5 py-3 font-semibold">Trạng thái</th>
                    <th className="px-5 py-3 font-semibold"> </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {transactions.map(transaction => (
                    <tr key={transaction.id}>
                      <td className="px-5 py-4">
                        <p className="font-semibold text-slate-800">{transaction.description}</p>
                        {transaction.orderCode && <p className="mt-1 text-xs text-slate-400">Mã: {transaction.orderCode}</p>}
                      </td>
                      <td className="px-5 py-4 text-slate-500">{formatDate(transaction.createdAt)}</td>
                      <td className="px-5 py-4 font-semibold text-slate-700">{transaction.amount ? formatCurrency(transaction.amount) : "—"}</td>
                      <td className={`px-5 py-4 font-bold ${transaction.tokens < 0 ? "text-red-600" : "text-emerald-700"}`}>
                        {transaction.tokens > 0 ? `+${transaction.tokens}` : transaction.tokens || "—"}
                      </td>
                      <td className="px-5 py-4">
                        <span className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-semibold ${transaction.status === "paid" ? "bg-emerald-50 text-emerald-700" : transaction.status === "pending" ? "bg-amber-50 text-amber-800" : "bg-slate-100 text-slate-600"}`}>
                          {transaction.status === "paid" && <Check size={12} aria-hidden="true" />}
                          {transactionStatus(transaction.status)}
                        </span>
                      </td>
                      <td className="px-5 py-4 text-right">
                        {transaction.status === "pending" && transaction.orderCode && (
                          <button
                            type="button"
                            onClick={() => {
                              if (transaction.orderCode !== undefined) void resumePayment(transaction.orderCode)
                            }}
                            className="font-semibold text-[#C92327] hover:underline"
                          >
                            Mở lại QR
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {paymentOrder && paymentModalOpen && (
        <div
          className="billing-payment-backdrop fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-sm"
          onMouseDown={event => {
            if (event.target === event.currentTarget) setPaymentModalOpen(false)
          }}
        >
          <section
            role="dialog"
            aria-modal="true"
            aria-labelledby="billing-payment-title"
            className="billing-payment-dialog billing-panel flex max-h-[92vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white text-slate-800 shadow-2xl"
          >
            <header className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
              <div>
                <h2 id="billing-payment-title" className="text-base font-bold">
                  {paymentOrder.type === "storage_renewal" ? "Thanh toán gia hạn lưu trữ" : "Thanh toán gói video"}
                </h2>
                <p className="mt-1 text-xs text-slate-500">Đơn hàng #{paymentOrder.orderCode}</p>
              </div>
              <button
                type="button"
                onClick={() => setPaymentModalOpen(false)}
                aria-label="Đóng hướng dẫn thanh toán"
                className="flex size-9 items-center justify-center rounded-full text-slate-500 transition hover:bg-slate-100 hover:text-slate-800"
              >
                <X size={18} />
              </button>
            </header>
            <div className="overflow-y-auto p-5">
              <div className="grid gap-5 md:grid-cols-[1fr_260px]">
                <div>
                  <span className={`inline-flex rounded-md px-2.5 py-1 text-[11px] font-bold ${paymentOrder.status === "paid" ? "bg-emerald-50 text-emerald-700" : "bg-red-50 text-[#C92327]"}`}>
                    {paymentOrder.status === "paid" ? "Đã thanh toán" : paymentOrder.status === "pending" ? "Thanh toán qua ngân hàng · PayOS" : transactionStatus(paymentOrder.status)}
                  </span>
                  <div className="mt-4 divide-y divide-slate-200 text-sm">
                    <div className="flex justify-between gap-4 py-2.5">
                      <span className="text-slate-500">Gói đã chọn</span>
                      <span className="text-right font-semibold">{paymentOrder.description}</span>
                    </div>
                    <div className="flex justify-between gap-4 py-2.5">
                      <span className="text-slate-500">Tài khoản</span>
                      <span className="text-right font-semibold">{paymentOrder.customerName}</span>
                    </div>
                    {paymentOrder.type === "video_package" && (
                      <div className="flex justify-between gap-4 py-2.5">
                        <span className="text-slate-500">Token sau khi mua</span>
                        <span className="text-right font-semibold">
                          {paymentOrder.status === "paid"
                            ? summary?.balance.tokensAvailable ?? paymentOrder.tokensAfterPurchase
                            : paymentOrder.tokensAfterPurchase ?? "—"} token
                        </span>
                      </div>
                    )}
                    {paymentOrder.type === "storage_renewal" && (
                      <div className="flex justify-between gap-4 py-2.5">
                        <span className="text-slate-500">Video gia hạn</span>
                        <span className="max-w-[65%] truncate text-right font-semibold">
                          {videos.find(video => video.id === paymentOrder.videoId)?.title || videos.find(video => video.id === paymentOrder.videoId)?.filename || paymentOrder.videoId}
                        </span>
                      </div>
                    )}
                    <div className="flex items-center justify-between gap-4 py-3">
                      <span className="text-slate-500">Tổng thanh toán</span>
                      <span className="text-xl font-black text-[#C92327]">
                        {formatCurrency(paymentOrder.amount ?? 0)}
                      </span>
                    </div>
                  </div>
                  {paymentOrder.status === "pending" && (
                    <div className="mt-4 rounded-xl border border-slate-200 bg-slate-50 p-4">
                      <p className="text-xs font-bold text-slate-700">Thông tin nhận thanh toán</p>
                      <dl className="mt-2 space-y-2 text-xs">
                        <div className="flex justify-between gap-3">
                          <dt className="text-slate-500">Ngân hàng (BIN)</dt>
                          <dd className="font-semibold">{paymentOrder.bankBin || "PayOS"}</dd>
                        </div>
                        <div className="flex justify-between gap-3">
                          <dt className="text-slate-500">Chủ tài khoản</dt>
                          <dd className="text-right font-semibold">{paymentOrder.accountName}</dd>
                        </div>
                        <div className="flex justify-between gap-3">
                          <dt className="text-slate-500">Số tài khoản</dt>
                          <dd className="font-semibold">{paymentOrder.accountNumber}</dd>
                        </div>
                      </dl>
                    </div>
                  )}
                  {paymentOrder.status === "pending" && (
                    <p className="mt-3 text-xs leading-relaxed text-slate-500">
                      Mở ứng dụng ngân hàng và quét mã QR. Nội dung, số tiền và thông tin đơn hàng đã được tạo sẵn; token sẽ được cộng tự động sau khi PayOS xác nhận thanh toán.
                    </p>
                  )}
                </div>
                <div className="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-300 bg-slate-50 p-4 text-center">
                  {paymentOrder.status === "paid" ? (
                    <div className="flex size-16 items-center justify-center rounded-full bg-emerald-100 text-emerald-700">
                      <Check size={30} />
                    </div>
                  ) : paymentOrder.qrCode ? (
                    <div className="rounded-lg bg-white p-3 shadow-sm">
                      <QRCodeSVG value={paymentOrder.qrCode} size={210} level="M" includeMargin />
                    </div>
                  ) : (
                    <CreditCard size={42} className="text-[#C92327]" />
                  )}
                  <p className="mt-3 text-sm font-bold">
                    {paymentOrder.status === "paid" ? "Thanh toán thành công" : "Quét mã để thanh toán"}
                  </p>
                  {paymentOrder.status === "pending" && (
                    <p className="mt-1 text-xs text-slate-500">
                      Hệ thống tự kiểm tra giao dịch sau mỗi 5 giây.
                    </p>
                  )}
                </div>
              </div>
            </div>
            <footer className="flex flex-wrap items-center justify-end gap-2 border-t border-slate-200 px-5 py-4">
              {paymentOrder.status === "pending" && (
                <>
                  <a
                    href={paymentOrder.checkoutUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="rounded-lg border border-slate-200 px-3.5 py-2.5 text-xs font-semibold text-slate-600 transition hover:border-[#C92327] hover:text-[#C92327]"
                  >
                    Mở trang PayOS
                  </a>
                  <button
                    type="button"
                    onClick={() => void updatePaymentStatus(paymentOrder.orderCode)}
                    disabled={checkingPayment}
                    className="inline-flex items-center gap-2 rounded-lg bg-[#C92327] px-4 py-2.5 text-xs font-bold text-white transition hover:bg-[#a91d21] disabled:opacity-60"
                  >
                    {checkingPayment && <LoaderCircle size={14} className="animate-spin" />}
                    Tôi đã thanh toán
                  </button>
                </>
              )}
              {paymentOrder.status !== "pending" && (
                <button
                  type="button"
                  onClick={() => setPaymentModalOpen(false)}
                  className="rounded-lg bg-[#C92327] px-4 py-2.5 text-xs font-bold text-white transition hover:bg-[#a91d21]"
                >
                  Đóng
                </button>
              )}
            </footer>
          </section>
        </div>
      )}
    </div>
  )
}
