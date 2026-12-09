import { useState, type FormEvent } from "react"
import { ArrowRight, LoaderCircle, LockKeyhole, Mail, UserRound } from "lucide-react"
import { apiFetch } from "./shared"

export interface AuthUser {
  id: string
  email: string
  displayName: string
  brandName: string
  notificationEmail: string
}

interface AuthPageProps {
  initialError?: string
  onAuthenticated: (user: AuthUser) => void
}

type AuthMode = "login" | "register"

export default function AuthPage({ initialError, onAuthenticated }: AuthPageProps) {
  const [mode, setMode] = useState<AuthMode>("login")
  const [displayName, setDisplayName] = useState("")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [confirmPassword, setConfirmPassword] = useState("")
  const [error, setError] = useState("")
  const [submitting, setSubmitting] = useState(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    if (mode === "register" && password !== confirmPassword) {
      setError("Mật khẩu xác nhận chưa khớp.")
      return
    }

    setSubmitting(true)
    try {
      const response = await apiFetch(`/api/auth/${mode === "register" ? "register" : "login"}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ...(mode === "register" ? { displayName } : {}),
          email,
          password,
        }),
      })
      const payload = await response.json() as { data?: AuthUser; error?: string }
      if (!response.ok || !payload.data) {
        setError(payload.error ?? "Không thể hoàn tất yêu cầu. Vui lòng thử lại.")
        return
      }
      onAuthenticated(payload.data)
    } catch {
      setError("Không thể kết nối máy chủ. Hãy kiểm tra kết nối rồi thử lại.")
    } finally {
      setSubmitting(false)
    }
  }

  const isRegister = mode === "register"

  return (
    <main className="auth-screen flex min-h-screen items-center justify-center px-5 py-10">
      <section className="auth-card w-full max-w-md rounded-2xl border border-slate-200 bg-white p-7 shadow-lg sm:p-9">
        <div className="mb-7 flex flex-col items-center text-center">
          <img
            src="/ai-ads-studio-logo.png"
            alt="AdsVideo"
            className="mb-3 size-16 object-cover"
          />
          <h1 className="text-2xl font-extrabold text-[#C92327]">AdsVideo</h1>
          <p className="mt-2 text-sm text-slate-500">
            {isRegister ? "Tạo tài khoản và nhận 5 token miễn phí" : "Đăng nhập vào không gian làm việc"}
          </p>
        </div>

        {(error || initialError) && (
          <div
            role="alert"
            className="mb-5 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700"
          >
            {error || initialError}
          </div>
        )}

        <form className="space-y-4" onSubmit={handleSubmit}>
          {isRegister && (
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium text-slate-700">Tên hiển thị</span>
              <span className="relative block">
                <UserRound className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" size={17} aria-hidden="true" />
                <input
                  autoComplete="name"
                  required
                  maxLength={80}
                  value={displayName}
                  onChange={event => setDisplayName(event.target.value)}
                  className="auth-input w-full rounded-xl border border-slate-200 bg-white py-3 pl-10 pr-3 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                  placeholder="Tên của bạn"
                />
              </span>
            </label>
          )}

          <label className="block">
            <span className="mb-1.5 block text-sm font-medium text-slate-700">Email</span>
            <span className="relative block">
              <Mail className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" size={17} aria-hidden="true" />
              <input
                autoComplete="email"
                required
                type="email"
                value={email}
                onChange={event => setEmail(event.target.value)}
                className="auth-input w-full rounded-xl border border-slate-200 bg-white py-3 pl-10 pr-3 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                placeholder="ban@example.com"
              />
            </span>
          </label>

          <label className="block">
            <span className="mb-1.5 block text-sm font-medium text-slate-700">Mật khẩu</span>
            <span className="relative block">
              <LockKeyhole className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" size={17} aria-hidden="true" />
              <input
                autoComplete={isRegister ? "new-password" : "current-password"}
                required
                minLength={8}
                type="password"
                value={password}
                onChange={event => setPassword(event.target.value)}
                className="auth-input w-full rounded-xl border border-slate-200 bg-white py-3 pl-10 pr-3 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                placeholder={isRegister ? "Tối thiểu 8 ký tự" : "Nhập mật khẩu"}
              />
            </span>
          </label>

          {isRegister && (
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium text-slate-700">Xác nhận mật khẩu</span>
              <input
                autoComplete="new-password"
                required
                minLength={8}
                type="password"
                value={confirmPassword}
                onChange={event => setConfirmPassword(event.target.value)}
                className="auth-input w-full rounded-xl border border-slate-200 bg-white px-3 py-3 text-sm text-slate-800 outline-none transition focus:border-[#C92327] focus:ring-2 focus:ring-red-100"
                placeholder="Nhập lại mật khẩu"
              />
            </label>
          )}

          {isRegister && (
            <p className="text-xs leading-relaxed text-slate-500">
              Bạn nhận 5 token miễn phí khi đăng ký; mỗi video tạo thành công dùng 1 token. Mật khẩu cần ít nhất 8 ký tự và không quá 72 byte. Dữ liệu video và tác vụ được lưu riêng cho tài khoản của bạn.
            </p>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="flex w-full items-center justify-center gap-2 rounded-xl bg-gradient-to-r from-[#C92327] to-[#E23A34] px-4 py-3 text-sm font-semibold text-white shadow-sm transition hover:brightness-105 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {submitting
              ? <LoaderCircle size={17} className="animate-spin" aria-hidden="true" />
              : <ArrowRight size={17} aria-hidden="true" />}
            {submitting ? "Đang xử lý..." : isRegister ? "Tạo tài khoản" : "Đăng nhập"}
          </button>
        </form>

        <p className="mt-6 text-center text-sm text-slate-500">
          {isRegister ? "Đã có tài khoản?" : "Chưa có tài khoản?"}{" "}
          <button
            type="button"
            onClick={() => {
              setMode(isRegister ? "login" : "register")
              setError("")
            }}
            className="font-semibold text-[#C92327] hover:underline"
          >
            {isRegister ? "Đăng nhập" : "Đăng ký"}
          </button>
        </p>
      </section>
    </main>
  )
}
