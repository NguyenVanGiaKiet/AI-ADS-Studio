import { useCallback, useEffect, useState } from "react"
import {
  BarChart3,
  BookOpen,
  ChevronRight,
  Coins,
  Film,
  History,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Settings,
  Sun,
  UserRound,
  Video,
  WalletCards,
} from "lucide-react"
import type { LucideIcon } from "lucide-react"
import { apiFetch } from "./pages/shared"

import AnalyticsPage from "./pages/AnalyticsPage"
import AuthPage, { type AuthUser } from "./pages/AuthPage"
import RemixVideoPage from "./pages/RemixVideoPage"
import DashboardPage from "./pages/DashboardPage"
import ProjectsPage from "./pages/ProjectsPage"
import SettingsPage from "./pages/SettingsPage"
import TemplatesPage from "./pages/TemplatesPage"
import CreatedVideosPage from "./pages/CreatedVideosPage"
import BillingPage from "./pages/BillingPage"
import AccountPage from "./pages/AccountPage"

type Tab = "dashboard" | "create" | "videos" | "billing" | "projects" | "templates" | "analytics" | "settings" | "account"
type Theme = "dark" | "light"
const ACTIVE_TAB_KEY = "ai-ads-studio:active-tab"
const THEME_KEY = "ai-ads-studio:theme"

const NAV_ITEMS: { id: Tab; label: string; icon: LucideIcon }[] = [
  { id: "dashboard", label: "Tổng quan", icon: LayoutDashboard },
  { id: "create", label: "Tạo video", icon: Video },
  { id: "videos", label: "Video đã tạo", icon: Film },
  { id: "billing", label: "Mua video", icon: WalletCards },
  { id: "projects", label: "Lịch sử tác vụ", icon: History },
  { id: "templates", label: "Hướng dẫn", icon: BookOpen },
  { id: "analytics", label: "Thống kê", icon: BarChart3 },
  { id: "settings", label: "Hệ thống", icon: Settings },
  { id: "account", label: "Tài khoản", icon: UserRound },
]

function Sidebar({
  active,
  onNav,
  theme,
  onThemeToggle,
  user,
  onLogout,
}: {
  active: Tab
  onNav: (tab: Tab) => void
  theme: Theme
  onThemeToggle: () => void
  user: AuthUser
  onLogout: () => void
}) {
  return (
    <aside
      className="app-sidebar relative flex h-full min-h-screen w-52 flex-col border-r border-slate-200 bg-white"
    >
      <div className="border-b border-slate-100 px-4 pb-5 pt-6">
        <div className="flex flex-col items-center gap-2.5">
          <img
            src="/ai-ads-studio-logo.png"
            alt="AdsVideo"
            className="size-14 object-cover"
          />
          <div className="text-center">
            <div className="font-['Be Vietnam Pro'] text-lg font-black leading-tight text-[#C92327]">
              AdsVideo
            </div>
            <div className="mt-0.5 text-[10px] text-slate-500">
              Tạo video bán hàng bằng AI
            </div>
          </div>
        </div>
      </div>
      <nav className="custom-scroll flex-1 space-y-1 overflow-y-auto px-3 py-5">
        <p className="mb-2 px-2 text-[10px] font-bold uppercase tracking-wider text-slate-400">
          Sáng tạo video
        </p>
        {NAV_ITEMS.slice(0, 4).map((item) => {
          const isActive = active === item.id
          const Icon = item.icon

          return (
            <button
              key={item.id}
              onClick={() => onNav(item.id)}
              className={`app-nav-item group flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left text-sm transition-colors ${
                isActive
                  ? "bg-[#C92327] font-semibold text-white shadow-sm"
                  : "text-slate-600 hover:bg-slate-50 hover:text-slate-900"
              }`}
            >
              <Icon
                className={isActive ? "text-white" : "text-slate-500"}
                size={18}
                strokeWidth={1.8}
                aria-hidden="true"
              />
              <span className="font-medium">{item.label}</span>
            </button>
          )
        })}
        <p className="mb-2 mt-7 px-2 text-[10px] font-bold uppercase tracking-wider text-slate-400">
          Quản lý & hỗ trợ
        </p>
        {NAV_ITEMS.slice(4).map((item) => {
          const isActive = active === item.id
          const Icon = item.icon

          return (
            <button
              key={item.id}
              onClick={() => onNav(item.id)}
              className={`app-nav-item group flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left text-sm transition-colors ${
                isActive
                  ? "bg-[#C92327] font-semibold text-white shadow-sm"
                  : "text-slate-600 hover:bg-slate-50 hover:text-slate-900"
              }`}
            >
              <Icon
                className={isActive ? "text-white" : "text-slate-500"}
                size={18}
                strokeWidth={1.8}
                aria-hidden="true"
              />
              <span className="font-medium">{item.label}</span>
            </button>
          )
        })}
      </nav>
      <div className="border-t border-slate-100 px-3 py-4">
        <div className="mb-2 flex items-center gap-2 rounded-lg px-2 py-2">
          <div className="flex size-8 shrink-0 items-center justify-center rounded-full bg-red-100 text-xs font-bold text-[#C92327]">
            {user.displayName.trim().split(/\s+/).map(part => part[0]).slice(-2).join("").toUpperCase()}
          </div>
          <div className="min-w-0 flex-1">
            <div className="truncate text-xs font-semibold text-slate-800">{user.displayName}</div>
            <div className="truncate text-[10px] text-slate-500">{user.email}</div>
          </div>
        </div>
        <button
          type="button"
          onClick={onThemeToggle}
          aria-label={`Chuyển sang chế độ ${theme === "dark" ? "sáng" : "tối"}`}
          aria-pressed={theme === "light"}
          className="flex w-full items-center gap-2 rounded-lg px-3 py-2.5 text-left text-xs font-medium text-slate-600 transition hover:bg-slate-50"
        >
          {theme === "dark"
            ? <Sun size={16} strokeWidth={1.8} aria-hidden="true" />
            : <Moon size={16} strokeWidth={1.8} aria-hidden="true" />}
          Chế độ {theme === "dark" ? "sáng" : "tối"}
        </button>
        <button
          type="button"
          onClick={onLogout}
          className="flex w-full items-center gap-2 rounded-lg px-3 py-2.5 text-left text-xs font-medium text-slate-600 transition hover:bg-slate-50 hover:text-[#C92327]"
        >
          <LogOut size={16} strokeWidth={1.8} aria-hidden="true" />
          Đăng xuất
        </button>
        <div className="px-3 pt-2 text-[10px] text-slate-400">
          AdsVideo · Sáng tạo video
        </div>
      </div>
    </aside>
  )
}

export default function App() {
  const [user, setUser] = useState<AuthUser | null>(null)
  const [authLoading, setAuthLoading] = useState(true)
  const [authError, setAuthError] = useState("")
  const [tokenBalance, setTokenBalance] = useState<number | null>(null)
  const [billingVideoId, setBillingVideoId] = useState<string | undefined>()
  const [billingInitialSection, setBillingInitialSection] = useState<"packages" | "storage">("packages")
  const updateTokenBalance = useCallback((balance: { tokensAvailable: number }) => {
    setTokenBalance(balance.tokensAvailable)
  }, [])
  const [activeTab, setActiveTab] = useState<Tab>(() => {
    const savedTab = window.localStorage.getItem(ACTIVE_TAB_KEY)
    return NAV_ITEMS.find(item => item.id === savedTab)?.id ?? "dashboard"
  })
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [theme, setTheme] = useState<Theme>(() => (
    window.localStorage.getItem(THEME_KEY) === "dark" ? "dark" : "light"
  ))

  useEffect(() => {
    let active = true
    apiFetch("/api/auth/me")
      .then(async response => {
        if (response.status === 401) return null
        if (!response.ok) throw new Error("Không thể kiểm tra phiên đăng nhập.")
        const payload = await response.json() as { data?: AuthUser }
        if (!payload.data) throw new Error("Phản hồi tài khoản không hợp lệ.")
        return payload.data
      })
      .then(authenticatedUser => {
        if (active) setUser(authenticatedUser)
      })
      .catch(() => {
        if (active) setAuthError("Không thể kết nối máy chủ. Hãy kiểm tra kết nối rồi thử lại.")
      })
      .finally(() => {
        if (active) setAuthLoading(false)
      })
    return () => {
      active = false
    }
  }, [])

  useEffect(() => {
    if (!user) {
      setTokenBalance(null)
      return
    }
    let active = true
    const fetchBalance = async () => {
      try {
        const response = await apiFetch("/api/billing/summary")
        if (!response.ok) throw new Error("Không thể tải số dư token.")
        const payload = await response.json() as { data?: { balance?: { tokensAvailable?: number } } }
        if (active && typeof payload.data?.balance?.tokensAvailable === "number") {
          setTokenBalance(payload.data.balance.tokensAvailable)
        }
      } catch (error) {
        console.error("Could not load token balance:", error)
      }
    }
    void fetchBalance()
    const interval = window.setInterval(fetchBalance, 30000)
    return () => {
      active = false
      window.clearInterval(interval)
    }
  }, [user])

  useEffect(() => {
    const handleExpiredSession = () => {
      setUser(null)
      setAuthError("Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.")
    }
    window.addEventListener("ads-video:session-expired", handleExpiredSession)
    return () => window.removeEventListener("ads-video:session-expired", handleExpiredSession)
  }, [])

  useEffect(() => {
    window.localStorage.setItem(ACTIVE_TAB_KEY, activeTab)
  }, [activeTab])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
      ?.setAttribute("content", theme === "dark" ? "#1b181c" : "#f7f7f8")
    window.localStorage.setItem(THEME_KEY, theme)
  }, [theme])

  const handleLogout = async () => {
    try {
      const response = await apiFetch("/api/auth/logout", { method: "POST" })
      if (!response.ok) throw new Error("Không thể đăng xuất.")
      setUser(null)
      setAuthError("")
    } catch {
      setAuthError("Không thể kết nối máy chủ để đăng xuất. Hãy thử lại.")
    }
  }

  const renderActivePage = () => {
    switch (activeTab) {
      case "dashboard":
        return <DashboardPage onNavigate={setActiveTab} displayName={user?.displayName ?? ""} />
      case "create":
        return null
      case "videos":
        return (
          <CreatedVideosPage
            onNavigateToCreate={() => setActiveTab("create")}
            onRenewStorage={videoId => {
              setBillingVideoId(videoId)
              setBillingInitialSection("storage")
              setActiveTab("billing")
            }}
          />
        )
      case "billing":
        return (
          <BillingPage
            initialVideoId={billingVideoId}
            initialSection={billingInitialSection}
            onBalanceChange={updateTokenBalance}
          />
        )
      case "account":
        if (!user) return null
        return (
          <AccountPage
            user={user}
            onUserUpdated={setUser}
            onNavigateToBilling={section => {
              setBillingVideoId(undefined)
              setBillingInitialSection(section)
              setActiveTab("billing")
            }}
          />
        )
      case "projects":
        return <ProjectsPage onNavigateToCreate={() => setActiveTab("create")} />
      case "templates":
        return <TemplatesPage onNavigateToCreate={() => setActiveTab("create")} />
      case "analytics":
        return <AnalyticsPage />
      case "settings":
        return <SettingsPage />
      default:
        return <DashboardPage onNavigate={setActiveTab} displayName={user?.displayName ?? ""} />
    }
  }

  if (authLoading) {
    return (
      <main className="auth-screen flex min-h-screen items-center justify-center">
        <div className="flex items-center gap-3 text-sm text-slate-500">
          <span className="size-5 animate-spin rounded-full border-2 border-[#C92327] border-r-transparent" />
          Đang kiểm tra phiên đăng nhập...
        </div>
      </main>
    )
  }

  if (!user) {
    return (
      <AuthPage
        initialError={authError}
        onAuthenticated={authenticatedUser => {
          setUser(authenticatedUser)
          setAuthError("")
        }}
      />
    )
  }

  return (
    <div className="app-shell relative flex min-h-screen bg-[#F7F7F8] text-slate-800">
      <div
        className={`fixed inset-0 z-40 transition-all duration-300 lg:static lg:z-auto lg:w-52 lg:shrink-0 ${
          sidebarOpen
            ? "pointer-events-auto"
            : "pointer-events-none lg:pointer-events-auto"
        }`}
      >
        <div
          className={`absolute inset-0 bg-slate-900/30 backdrop-blur-sm transition-opacity duration-300 lg:hidden ${
            sidebarOpen ? "opacity-100" : "opacity-0"
          }`}
          onClick={() => setSidebarOpen(false)}
        />
        <div
          className={`absolute left-0 top-0 h-full transition-transform duration-300 lg:fixed lg:inset-y-0 lg:left-0 ${
            sidebarOpen ? "translate-x-0" : "-translate-x-full lg:translate-x-0"
          }`}
        >
          <Sidebar
            active={activeTab}
            theme={theme}
            user={user}
            onLogout={handleLogout}
            onThemeToggle={() => setTheme(current => current === "dark" ? "light" : "dark")}
            onNav={(tab) => {
              setActiveTab(tab)
              setSidebarOpen(false)
            }}
          />
        </div>
      </div>
      <button
        className="fixed right-4 top-3 z-30 flex size-10 items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-700 shadow-sm lg:hidden"
        onClick={() => setSidebarOpen(true)}
        aria-label="Open menu"
      >
        <Menu size={20} strokeWidth={1.8} aria-hidden="true" />
      </button>
      <main className="z-10 flex min-h-screen min-w-0 flex-1 flex-col">
        <header className="app-header flex h-[60px] shrink-0 items-center justify-between border-b border-slate-200 bg-white px-5 md:px-8">
          <div className="flex items-center gap-2 text-xs text-slate-500">
            <span>Không gian làm việc</span>
            <ChevronRight size={14} strokeWidth={1.8} aria-hidden="true" />
            <span className="font-semibold text-slate-800">
              {NAV_ITEMS.find(item => item.id === activeTab)?.label ?? "Tổng quan"}
            </span>
          </div>
          <button
            type="button"
            onClick={() => setActiveTab("billing")}
            className="inline-flex items-center gap-2 rounded-lg border border-red-100 bg-red-50 px-3 py-2 text-xs font-bold text-[#C92327] transition hover:bg-red-100"
          >
            <Coins size={15} aria-hidden="true" />
            {tokenBalance === null ? "Token" : `${tokenBalance} token`}
          </button>
        </header>
        <div className="page-scroll flex-1 overflow-y-auto p-5 pt-14 md:p-8 md:pt-6">
          {authError && (
            <p role="alert" className="mb-5 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">
              {authError}
            </p>
          )}
          {activeTab !== "create" && renderActivePage()}
          <div className={activeTab === "create" ? "block" : "hidden"}>
            <RemixVideoPage
              accountId={user.id}
              onBalanceChange={updateTokenBalance}
              onNavigateToBilling={() => {
                setBillingVideoId(undefined)
                setBillingInitialSection("packages")
                setActiveTab("billing")
              }}
            />
          </div>
        </div>
      </main>
    </div>
  )
}
