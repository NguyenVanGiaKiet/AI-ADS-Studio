import { Film, MessageSquareText, Mic, Package, Play, Sparkles } from "lucide-react"

import { ACCENTS } from "./shared"

const features = [
  {
    title: "Chế độ dựng",
    icon: Film,
    description:
      "Tiêu chuẩn cắt ghép bình thường; loại cảnh có mặt người bằng nhận diện cục bộ; hoặc zoom vùng dưới-trung tâm để hạn chế lộ mặt.",
    note: "Zoom sản phẩm là heuristic, không tự nhận diện được sản phẩm.",
  },
  {
    title: "Lời thoại và giọng đọc",
    icon: Mic,
    description:
      "Nhập thông tin sản phẩm để tạo lời quảng cáo và chọn giọng đọc tiếng Việt phù hợp với nội dung.",
    note: "Tính năng tạo lời thoại cần được thiết lập trước trong hệ thống.",
  },
  {
    title: "Phụ đề và thời lượng",
    icon: MessageSquareText,
    description:
      "Bật phụ đề karaoke theo lời thoại, chọn vị trí và kiểu hiển thị. Điều chỉnh tốc độ đọc trong khoảng 0,7x–1,3x và thời lượng đầu ra.",
    note: "Cần bật thay giọng đọc để dùng phụ đề lời thoại.",
  },
  {
    title: "Đầu ra và tải video",
    icon: Package,
    description:
      "Một tác vụ có thể tạo nhiều phiên bản từ video nguồn. Kiểm tra tiến trình ở Lịch sử tác vụ và xem hoặc tải file trong Video đã tạo.",
    note: "Ứng dụng chưa có template dựng sẵn hay số liệu hiệu quả mạng xã hội.",
  },
]

export default function TemplatesPage({
  onNavigateToCreate,
}: {
  onNavigateToCreate: () => void
}) {
  return (
    <div className="space-y-8 text-white">
      <header>
        <div className="mb-1 text-sm font-black uppercase tracking-widest text-[#FFE600]">
          <span className="inline-flex items-center gap-2">
            <Sparkles size={16} strokeWidth={1.8} aria-hidden="true" />
            Hướng dẫn sử dụng
          </span>
        </div>
        <h1 className="font-['Be Vietnam Pro'] text-3xl font-black md:text-4xl">
          Tạo video với <span className="gradient-text">AdsVideo</span>
        </h1>
        <p className="mt-3 max-w-3xl text-sm leading-relaxed text-white/60">
          Đây là hướng dẫn theo đúng các chức năng đang có trong ứng dụng, không
          phải thư viện template hoặc dữ liệu mẫu.
        </p>
      </header>

      <ol className="grid gap-5 md:grid-cols-2">
        {features.map((feature, index) => (
          <li
            key={feature.title}
            className="rounded-3xl border-4 bg-[#2D1B4E] p-6"
            style={{
              borderColor: ACCENTS[index],
              boxShadow: `7px 7px 0 ${ACCENTS[(index + 1) % ACCENTS.length]}`,
            }}
          >
            <div className="flex items-center gap-3">
              <feature.icon className="text-[#C92327]" size={28} strokeWidth={1.7} aria-hidden="true" />
              <h2 className="font-['Be Vietnam Pro'] text-base font-black" style={{ color: ACCENTS[index] }}>
                {index + 1}. {feature.title}
              </h2>
            </div>
            <p className="mt-4 text-sm leading-relaxed text-white/75">
              {feature.description}
            </p>
            <p className="mt-3 border-t border-dashed border-white/15 pt-3 text-xs leading-relaxed text-white/45">
              {feature.note}
            </p>
          </li>
        ))}
      </ol>

      <button
        type="button"
        onClick={onNavigateToCreate}
        className="inline-flex items-center gap-2 rounded-full border-4 border-[#FFE600] bg-gradient-to-r from-[#FF3AF2] via-[#7B2FFF] to-[#00F5D4] px-7 py-3 text-xs font-black uppercase tracking-widest text-white transition hover:scale-105"
      >
        <Play size={14} aria-hidden="true" />
        Bắt đầu remix video
      </button>
    </div>
  )
}
