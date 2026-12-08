import { useEffect, useState } from "react"
import {
  BarChart3,
  BookOpen,
  ChevronRight,
  Film,
  History,
  LayoutDashboard,
  Menu,
  Moon,
  Settings,
  Sun,
  Video,
} from "lucide-react"
import type { LucideIcon } from "lucide-react"

import AnalyticsPage from "./pages/AnalyticsPage"
import RemixVideoPage from "./pages/RemixVideoPage"
import DashboardPage from "./pages/DashboardPage"
import ProjectsPage from "./pages/ProjectsPage"
import SettingsPage from "./pages/SettingsPage"
import TemplatesPage from "./pages/TemplatesPage"
import CreatedVideosPage from "./pages/CreatedVideosPage"

type Tab = "dashboard" | "create" | "videos" | "projects" | "templates" | "analytics" | "settings"
type Theme = "dark" | "light"
const ACTIVE_TAB_KEY = "ai-ads-studio:active-tab"
const THEME_KEY = "ai-ads-studio:theme"

const NAV_ITEMS: { id: Tab; label: string; icon: LucideIcon }[] = [
  { id: "dashboard", label: "Tổng quan", icon: LayoutDashboard },
  { id: "create", label: "Tạo video", icon: Video },
  { id: "videos", label: "Video đã tạo", icon: Film },
  { id: "projects", label: "Lịch sử tác vụ", icon: History },
  { id: "templates", label: "Hướng dẫn", icon: BookOpen },
  { id: "analytics", label: "Thống kê", icon: BarChart3 },
  { id: "settings", label: "Hệ thống", icon: Settings },
]

function Sidebar({
  active,
  onNav,
  theme,
  onThemeToggle,
}: {
  active: Tab
  onNav: (tab: Tab) => void
  theme: Theme
  onThemeToggle: () => void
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
        <div className="px-3 pt-2 text-[10px] text-slate-400">
          AdsVideo · Sáng tạo video
        </div>
      </div>
    </aside>
  )
}

export default function App() {
  const [activeTab, setActiveTab] = useState<Tab>(() => {
    const savedTab = window.localStorage.getItem(ACTIVE_TAB_KEY)
    return NAV_ITEMS.find(item => item.id === savedTab)?.id ?? "dashboard"
  })
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [theme, setTheme] = useState<Theme>(() => (
    window.localStorage.getItem(THEME_KEY) === "dark" ? "dark" : "light"
  ))

  useEffect(() => {
    window.localStorage.setItem(ACTIVE_TAB_KEY, activeTab)
  }, [activeTab])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
      ?.setAttribute("content", theme === "dark" ? "#1b181c" : "#f7f7f8")
    window.localStorage.setItem(THEME_KEY, theme)
  }, [theme])

  const renderActivePage = () => {
    switch (activeTab) {
      case "dashboard":
        return <DashboardPage onNavigate={setActiveTab} />
      case "create":
        return null
      case "videos":
        return <CreatedVideosPage onNavigateToCreate={() => setActiveTab("create")} />
      case "projects":
        return <ProjectsPage onNavigateToCreate={() => setActiveTab("create")} />
      case "templates":
        return <TemplatesPage onNavigateToCreate={() => setActiveTab("create")} />
      case "analytics":
        return <AnalyticsPage />
      case "settings":
        return <SettingsPage />
      default:
        return <DashboardPage onNavigate={setActiveTab} />
    }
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
        </header>
        <div className="page-scroll flex-1 overflow-y-auto p-5 pt-14 md:p-8 md:pt-6">
          {activeTab !== "create" && renderActivePage()}
          <div className={activeTab === "create" ? "block" : "hidden"}>
            <RemixVideoPage />
          </div>
        </div>
      </main>
    </div>
  )
}
