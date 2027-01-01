import { HugeiconsIcon, type HugeiconsProps, type IconSvgElement } from "@hugeicons/react";
import {
  Activity01Icon, Add01Icon, ArrowExpandIcon, ArrowLeft02Icon, ArrowLeftDoubleIcon, ArrowRight02Icon,
  ArrowShrinkIcon, ArrowUp02Icon, ArrowUpRight01Icon, Attachment01Icon, BanIcon,
  BookMarkedIcon, BookOpenIcon, BookmarkIcon, BubbleChatIcon, Building03Icon,
  CalendarDaysIcon, CameraIcon, Cancel01Icon, ChartNoAxesColumnIcon, ChevronDownIcon,
  ChevronRightIcon, ChevronUpIcon, CircleCheckIcon, CircleDashedIcon, CircleXIcon,
  Clock01Icon, CloudServerIcon, CodeXmlIcon, CommandIcon, CopyIcon, CreditCardIcon,
  CrownIcon, DashboardSpeed01Icon, DashboardSquare02Icon, DashboardSquareAddIcon,
  DatabaseIcon, Delete02Icon, DownloadIcon, Edit02Icon, ExternalLinkIcon, EyeIcon,
  File01Icon, FilePenLineIcon, FileTextIcon, FingerPrintIcon, Folder01Icon, GitBranchIcon,
  GlobalIcon, GridViewIcon, HammerIcon, HelpCircleIcon, Home03Icon, InboxIcon, InformationCircleIcon, KeyRoundIcon,
  Layers01Icon, Layers02Icon, LayersIcon, Link02Icon, LoaderCircleIcon, LockKeyholeIcon,
  Menu01Icon, MessageSquareIcon, MicIcon, MinusIcon, MonitorIcon, MoreHorizontalIcon,
  Notification01Icon, PackageIcon, PanelsTopLeftIcon, PauseCircleIcon, PauseIcon,
  PlayCircleIcon, PlayIcon, PuzzleIcon, ReceiptTextIcon, ReplyIcon, Robot01Icon, RocketIcon,
  Search01Icon, ServerStack01Icon, Settings01Icon, ShieldCheckIcon, SidebarLeftIcon,
  SlidersHorizontalIcon, SparklesIcon, SquarePenIcon, SquareTerminalIcon, TerminalIcon,
  TestTubeDiagonalIcon, Tick02Icon, TimerIcon, TriangleAlertIcon, UnfoldMoreIcon,
  Unlink02Icon, User02Icon, WorkflowSquare10Icon, ZapIcon,
} from "@hugeicons/core-free-icons";

// Keep the same stroke, accessibility defaults and size API in both the
// public preview and the signed-in workspace. Import only the glyphs we use.
type Props = Omit<HugeiconsProps, "icon">;

function glyph(icon: IconSvgElement) {
  return function Icon({ strokeWidth = 1.7, ...props }: Props) {
    return <HugeiconsIcon icon={icon} aria-hidden={props["aria-label"] ? undefined : true}
      data-ui-icon="" strokeWidth={strokeWidth} {...props} />;
  };
}

export type UIIcon = ReturnType<typeof glyph>;

export const Activity = /* @__PURE__ */ glyph(Activity01Icon);
export const ArrowLeft = /* @__PURE__ */ glyph(ArrowLeft02Icon);
export const CollapsePanel = /* @__PURE__ */ glyph(ArrowLeftDoubleIcon);
export const ArrowRight = /* @__PURE__ */ glyph(ArrowRight02Icon);
export const ArrowUp = /* @__PURE__ */ glyph(ArrowUp02Icon);
export const ArrowUpRight = /* @__PURE__ */ glyph(ArrowUpRight01Icon);
export const Attachment = /* @__PURE__ */ glyph(Attachment01Icon);
export const Ban = /* @__PURE__ */ glyph(BanIcon);
export const Bell = /* @__PURE__ */ glyph(Notification01Icon);
export const Blocks = /* @__PURE__ */ glyph(DashboardSquare02Icon);
export const BookMarked = /* @__PURE__ */ glyph(BookMarkedIcon);
export const BookOpen = /* @__PURE__ */ glyph(BookOpenIcon);
export const Bookmark = /* @__PURE__ */ glyph(BookmarkIcon);
export const Bot = /* @__PURE__ */ glyph(Robot01Icon);
export const Box = /* @__PURE__ */ glyph(PackageIcon);
export const Boxes = /* @__PURE__ */ glyph(Layers01Icon);
export const Building2 = /* @__PURE__ */ glyph(Building03Icon);
export const CalendarDays = /* @__PURE__ */ glyph(CalendarDaysIcon);
export const Camera = /* @__PURE__ */ glyph(CameraIcon);
export const ChartNoAxesColumn = /* @__PURE__ */ glyph(ChartNoAxesColumnIcon);
export const Check = /* @__PURE__ */ glyph(Tick02Icon);
export const ChevronDown = /* @__PURE__ */ glyph(ChevronDownIcon);
export const ChevronRight = /* @__PURE__ */ glyph(ChevronRightIcon);
export const ChevronUp = /* @__PURE__ */ glyph(ChevronUpIcon);
export const ChevronsUpDown = /* @__PURE__ */ glyph(UnfoldMoreIcon);
export const CircleCheck = /* @__PURE__ */ glyph(CircleCheckIcon);
export const CircleDashed = /* @__PURE__ */ glyph(CircleDashedIcon);
export const CircleHelp = /* @__PURE__ */ glyph(HelpCircleIcon);
export const CirclePause = /* @__PURE__ */ glyph(PauseCircleIcon);
export const CirclePlay = /* @__PURE__ */ glyph(PlayCircleIcon);
export const CircleX = /* @__PURE__ */ glyph(CircleXIcon);
export const Clock3 = /* @__PURE__ */ glyph(Clock01Icon);
export const CloudServer = /* @__PURE__ */ glyph(CloudServerIcon);
export const CodeXml = /* @__PURE__ */ glyph(CodeXmlIcon);
export const Command = /* @__PURE__ */ glyph(CommandIcon);
export const Copy = /* @__PURE__ */ glyph(CopyIcon);
export const CreditCard = /* @__PURE__ */ glyph(CreditCardIcon);
export const Crown = /* @__PURE__ */ glyph(CrownIcon);
export const Customize = /* @__PURE__ */ glyph(DashboardSquareAddIcon);
export const Database = /* @__PURE__ */ glyph(DatabaseIcon);
export const Download = /* @__PURE__ */ glyph(DownloadIcon);
export const Edit = /* @__PURE__ */ glyph(Edit02Icon);
export const ExternalLink = /* @__PURE__ */ glyph(ExternalLinkIcon);
export const Eye = /* @__PURE__ */ glyph(EyeIcon);
export const File = /* @__PURE__ */ glyph(File01Icon);
export const FilePenLine = /* @__PURE__ */ glyph(FilePenLineIcon);
export const FileText = /* @__PURE__ */ glyph(FileTextIcon);
export const Fingerprint = /* @__PURE__ */ glyph(FingerPrintIcon);
export const Folder = /* @__PURE__ */ glyph(Folder01Icon);
export const Gauge = /* @__PURE__ */ glyph(DashboardSpeed01Icon);
export const Gear = /* @__PURE__ */ glyph(Settings01Icon);
export const GitBranch = /* @__PURE__ */ glyph(GitBranchIcon);
export const Globe = /* @__PURE__ */ glyph(GlobalIcon);
export const Hammer = /* @__PURE__ */ glyph(HammerIcon);
export const House = /* @__PURE__ */ glyph(Home03Icon);
export const Info = /* @__PURE__ */ glyph(InformationCircleIcon);
export const Inbox = /* @__PURE__ */ glyph(InboxIcon);
export const KeyRound = /* @__PURE__ */ glyph(KeyRoundIcon);
export const Layers = /* @__PURE__ */ glyph(LayersIcon);
export const Layers3 = /* @__PURE__ */ glyph(Layers02Icon);
export const LayoutGrid = /* @__PURE__ */ glyph(GridViewIcon);
export const Link2 = /* @__PURE__ */ glyph(Link02Icon);
export const LoaderCircle = /* @__PURE__ */ glyph(LoaderCircleIcon);
export const LockKeyhole = /* @__PURE__ */ glyph(LockKeyholeIcon);
export const Maximize2 = /* @__PURE__ */ glyph(ArrowExpandIcon);
export const Menu = /* @__PURE__ */ glyph(Menu01Icon);
export const MessageCircle = /* @__PURE__ */ glyph(BubbleChatIcon);
export const MessageSquare = /* @__PURE__ */ glyph(MessageSquareIcon);
export const Mic = /* @__PURE__ */ glyph(MicIcon);
export const Minimize2 = /* @__PURE__ */ glyph(ArrowShrinkIcon);
export const Minus = /* @__PURE__ */ glyph(MinusIcon);
export const Monitor = /* @__PURE__ */ glyph(MonitorIcon);
export const More = /* @__PURE__ */ glyph(MoreHorizontalIcon);
export const PanelLeft = /* @__PURE__ */ glyph(SidebarLeftIcon);
export const PanelsTopLeft = /* @__PURE__ */ glyph(PanelsTopLeftIcon);
export const Pause = /* @__PURE__ */ glyph(PauseIcon);
export const Play = /* @__PURE__ */ glyph(PlayIcon);
export const Plus = /* @__PURE__ */ glyph(Add01Icon);
export const Profile = /* @__PURE__ */ glyph(User02Icon);
export const Puzzle = /* @__PURE__ */ glyph(PuzzleIcon);
export const ReceiptText = /* @__PURE__ */ glyph(ReceiptTextIcon);
export const Reply = /* @__PURE__ */ glyph(ReplyIcon);
export const Rocket = /* @__PURE__ */ glyph(RocketIcon);
export const Search = /* @__PURE__ */ glyph(Search01Icon);
export const Server = /* @__PURE__ */ glyph(ServerStack01Icon);
export const Settings2 = /* @__PURE__ */ glyph(SlidersHorizontalIcon);
export const ShieldCheck = /* @__PURE__ */ glyph(ShieldCheckIcon);
export const SlidersHorizontal = /* @__PURE__ */ glyph(SlidersHorizontalIcon);
export const Sparkles = /* @__PURE__ */ glyph(SparklesIcon);
export const SquarePen = /* @__PURE__ */ glyph(SquarePenIcon);
export const SquareTerminal = /* @__PURE__ */ glyph(SquareTerminalIcon);
export const Terminal = /* @__PURE__ */ glyph(TerminalIcon);
export const TestTubeDiagonal = /* @__PURE__ */ glyph(TestTubeDiagonalIcon);
export const Timer = /* @__PURE__ */ glyph(TimerIcon);
export const Trash = /* @__PURE__ */ glyph(Delete02Icon);
export const TriangleAlert = /* @__PURE__ */ glyph(TriangleAlertIcon);
export const Unlink2 = /* @__PURE__ */ glyph(Unlink02Icon);
export const Workflow = /* @__PURE__ */ glyph(WorkflowSquare10Icon);
export const X = /* @__PURE__ */ glyph(Cancel01Icon);
export const Zap = /* @__PURE__ */ glyph(ZapIcon);
