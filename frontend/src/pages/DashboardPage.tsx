import { useEffect, useState } from "react"
import { ArrowRight, Film, ListTodo, Timer } from "lucide-react"

import {
  ACCENTS,
  API_BASE,
  fetchApiData,
  formatDate,
  OutputVideo,
  RemixTask,
} from "./shared"

export default function DashboardPage({
  onNavigate,
  displayName,
}: {
  onNavigate: (tab: "create" | "videos" | "projects") => void
  displayName: string
}) {
  const [videos, setVideos] = useState<OutputVideo[]>([])
  const [tasks, setTasks] = useState<RemixTask[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")

  useEffect(() => {
    let active = true
    Promise.all([
      fetchApiData<OutputVideo[]>("/api/videos"),
      fetchApiData<RemixTask[]>("/api/remix/tasks"),
    ])
      .then(([videoData, taskData]) => {
        if (!active) return
        setVideos(videoData)
        setTasks(taskData)
      })
      .catch((requestError: unknown) => {
        if (active) {
          setError(
            requestError instanceof Error
              ? requestError.message
              : "Không thể tải dữ liệu tổng quan.",
          )
        }
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [])

  const activeTasks = tasks.filter(
    (task) => task.status === "pending" || task.status === "processing",
  ).length
  const totalDuration = videos.reduce((total, video) => total + video.duration, 0)
  const latestVideos = videos.slice(0, 4)

  return (
    <div className="space-y-6 text-white">
      <section className="dashboard-welcome">
        <h1 className="dashboard-greeting-title font-['Be Vietnam Pro'] text-2xl font-black">
          Chào {displayName}
        </h1>
        <p className="dashboard-greeting-subtitle mt-1 text-sm">
          Hôm nay, mình tạo video gì cho shop?
        </p>
      </section>
      <section
        className="dashboard-hero relative overflow-hidden rounded-3xl border border-l-4 border-[#C92327] bg-white p-6 md:p-7"
      >
        <div className="pointer-events-none absolute inset-0 pattern-mesh opacity-40" aria-hidden="true" />
        <div className="relative z-10 flex flex-col justify-between gap-6 md:flex-row md:items-center">
          <div>
            <div className="mb-3 text-xs font-bold uppercase tracking-widest text-[#C92327]">
              Sáng tạo đơn giản hơn
            </div>
            <h1 className="font-['Be Vietnam Pro'] text-3xl font-black leading-tight text-slate-900">
              Video bán hàng,
              <br />
              <span className="gradient-text">đậm chất thương hiệu.</span>
            </h1>
            <p className="mt-3 max-w-xl text-sm leading-relaxed text-white/70">
              Tải video nguồn, chọn cách dựng và tạo lời thoại tiếng Việt phù
              hợp với sản phẩm. Theo dõi và tải video đã xuất ngay trong ứng dụng.
            </p>
          </div>
          <button
            type="button"
            onClick={() => onNavigate("create")}
            className="shrink-0 rounded-lg bg-[#C92327] px-4 py-2.5 text-xs font-bold text-white transition hover:bg-[#aa1d21]"
          >
            Bắt đầu tạo video
          </button>
        </div>
      </section>

      {error && (
        <div className="rounded-2xl border-2 border-[#FF6B35] bg-[#2D1B4E] p-4 text-sm text-[#FFB08E]">
          Không thể tải số liệu: {error}. Hãy kiểm tra kết nối dịch vụ rồi tải
          lại trang.
        </div>
      )}

      <section>
        <h2 className="mb-4 font-['Be Vietnam Pro'] text-lg font-black uppercase tracking-wide">
          Tổng quan dữ liệu thực tế
        </h2>
        <div className="dashboard-stats grid grid-cols-1 gap-4 sm:grid-cols-3">
          {[
            {
              label: "Video đã tạo",
              value: loading ? "…" : error ? "—" : videos.length.toLocaleString("vi-VN"),
              note: "Tổng số video đầu ra",
              icon: Film,
            },
            {
              label: "Tác vụ đang chạy",
              value: loading ? "…" : error ? "—" : activeTasks.toLocaleString("vi-VN"),
              note: "Đang chờ hoặc đang xử lý",
              icon: ListTodo,
            },
            {
              label: "Tổng thời lượng",
              value: loading ? "…" : error ? "—" : `${totalDuration.toLocaleString("vi-VN")} giây`,
              note: "Cộng từ video đã xuất",
              icon: Timer,
            },
          ].map((stat, index) => (
            <div
              key={stat.label}
              className="rounded-3xl border-4 bg-[#2D1B4E] p-5"
              style={{
                borderColor: ACCENTS[index],
                boxShadow: `6px 6px 0 ${ACCENTS[(index + 1) % ACCENTS.length]}`,
              }}
            >
              <div className="flex items-center justify-between">
                <span className="text-xs font-black uppercase tracking-widest text-white/60">
                  {stat.label}
                </span>
                <stat.icon className="text-[#C92327]" size={20} strokeWidth={1.8} aria-hidden="true" />
              </div>
              <div className="mt-4 break-words font-['Be Vietnam Pro'] text-2xl font-black" style={{ color: ACCENTS[index] }}>
                {stat.value}
              </div>
              <p className="mt-2 text-xs text-white/45">{stat.note}</p>
            </div>
          ))}
        </div>
      </section>

      <section className="overflow-hidden rounded-3xl border-4 border-[#7B2FFF] bg-[#2D1B4E]">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b-2 border-dashed border-[#7B2FFF]/50 px-5 py-4">
          <h2 className="font-['Be Vietnam Pro'] text-sm font-black uppercase tracking-wide">
            Video mới tạo
          </h2>
          <button
            type="button"
            onClick={() => onNavigate("videos")}
            className="inline-flex items-center gap-1.5 text-xs font-black uppercase tracking-widest text-[#00F5D4] hover:text-[#FFE600]"
          >
            Mở thư viện
            <ArrowRight size={14} strokeWidth={1.8} aria-hidden="true" />
          </button>
        </div>
        {error ? (
          <p className="p-8 text-center text-sm text-white/50">
            Không thể hiển thị video mới tạo khi chưa tải được dữ liệu.
          </p>
        ) : latestVideos.length === 0 ? (
          <div className="p-8 text-center">
            <p className="text-sm font-bold text-white/70">
              {loading ? "Đang tải video…" : "Chưa có video đầu ra."}
            </p>
            {!loading && (
              <button
                type="button"
                onClick={() => onNavigate("create")}
                className="mt-4 rounded-full border-2 border-[#FFE600] px-5 py-2 text-xs font-black uppercase tracking-widest text-[#FFE600] transition hover:bg-[#FFE600] hover:text-[#0D0D1A]"
              >
                Bắt đầu remix
              </button>
            )}
          </div>
        ) : (
          <div className="divide-y divide-dashed divide-[#7B2FFF]/30">
            {latestVideos.map((video) => (
              <div key={video.id} className="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
                <div className="min-w-0">
                  <p className="truncate text-sm font-bold text-white">
                    {video.title || video.filename}
                  </p>
                  <p className="mt-1 text-xs text-white/45">
                    {video.duration}s · {formatDate(video.createdAt)}
                  </p>
                </div>
                <a
                  href={`${API_BASE}${video.url}`}
                  download
                  className="rounded-full border border-[#00F5D4] px-4 py-2 text-xs font-black text-[#00F5D4] hover:bg-[#00F5D4] hover:text-[#0D0D1A]"
                >
                  Tải xuống
                </a>
              </div>
            ))}
          </div>
        )}
      </section>

      <button
        type="button"
        onClick={() => onNavigate("projects")}
        className="text-xs font-bold text-white/45 underline decoration-dashed underline-offset-4 hover:text-white"
      >
        Xem lịch sử tác vụ remix
      </button>
    </div>
  )
}
