import React from "react";

export interface PingTask {
  clients?: string[];
  default_on?: boolean;
  id?: number;
  interval?: number;
  target?: string;
  target_family?: "" | "ipv4" | "ipv6";
  // reference 可选：路径归因用的参考目标（典型填本机网关）
  reference?: string;
  type?: string;
  probe_attempts?: number;
  probe_spacing_ms?: number;
  probe_timeout_ms?: number;
  http_mode?: "" | "legacy" | "status_aware";
  // http_probe_method: additive 探测方式；""/"get" 为历史行为（GET 下载整页），
  // "head" 只取响应头（405/501 时回退一次 GET），"range" 只取 1 字节（Range: bytes=0-0）
  http_probe_method?: "" | "get" | "head" | "range";
  http_expected_status?: string;
  ip_version_preference?: "" | "auto" | "4" | "6";
  [property: string]: any;
}
export interface Response {
  data: PingTask[];
  message: string;
  status: string;
  [property: string]: any;
}
export interface PingTaskContextType {
  pingTasks: PingTask[] | null;
  isLoading: boolean;
  error: string | null;
  schedulePending?: boolean | null;
  refresh: () => void;
}
export const PingTaskContext = React.createContext<PingTaskContextType | undefined>(
  undefined
);

export const usePingTask = () => {
  const context = React.useContext(PingTaskContext);
  if (!context) {
    throw new Error("usePingTask must be used within a PingTaskProvider");
  }
  return context;
};
