import { memo, useEffect, useRef } from "react";
import { createUniver, LocaleType, mergeLocales, defaultTheme, type FUniver, type IWorkbookData } from "@univerjs/presets";
import { UniverSheetsCorePreset } from "@univerjs/preset-sheets-core";
import { UniverSheetsDataValidationPreset } from "@univerjs/preset-sheets-data-validation";
import { UniverSheetsFilterPreset } from "@univerjs/preset-sheets-filter";
import UniverPresetSheetsCoreZhCN from "@univerjs/preset-sheets-core/locales/zh-CN";
import UniverPresetSheetsDataValidationZhCN from "@univerjs/preset-sheets-data-validation/locales/zh-CN";
import UniverPresetSheetsFilterZhCN from "@univerjs/preset-sheets-filter/locales/zh-CN";
import "@univerjs/preset-sheets-core/lib/index.css";
import "@univerjs/preset-sheets-data-validation/lib/index.css";
import "@univerjs/preset-sheets-filter/lib/index.css";

// UniverSheet：Univer 电子表格的 React 挂载壳（框架无关自渲染，React 只管生命周期）。
// workbookData 可省（省略时 Univer 自建默认工作簿，数据经 onReady 的 API setValues 填充——
// 手造 workbookData 缺默认 styles 会导致渲染 worker 读 null 崩溃白屏，勿回退此用法）。
// 卸载必须 dispose（官方 FIX_MEMORY_LEAK；StrictMode 双挂载安全——二次 effect 重建）。
// memo：父页面重渲染（如 setPreview 出弹窗）时跳过本组件——Univer 实例对 React 重渲染敏感，
// 任何触碰容器的行为都可能触发内部渲染任务崩溃（白屏根因链的一环）。
function UniverSheetImpl(props: {
  workbookData?: IWorkbookData;
  onReady?: (univerAPI: FUniver) => void;
  className?: string;
  height?: number | string;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  // 用 ref 固定 props 初值：effect 只在挂载时跑一次，避免父组件 re-render 重建 Univer 实例
  const initRef = useRef(props);
  initRef.current = props;

  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const { univer, univerAPI } = createUniver({
      locale: LocaleType.ZH_CN,
      locales: {
        [LocaleType.ZH_CN]: mergeLocales(
          UniverPresetSheetsCoreZhCN,
          UniverPresetSheetsDataValidationZhCN,
          UniverPresetSheetsFilterZhCN
        ),
      },
      theme: defaultTheme,
      presets: [
        UniverSheetsCorePreset({ container: host }),
        UniverSheetsDataValidationPreset(),
        UniverSheetsFilterPreset(),
      ],
    });
    univerAPI.createWorkbook(initRef.current.workbookData ?? {}); // 空 partial = Univer 自建默认工作簿（含默认 styles）
    initRef.current.onReady?.(univerAPI);
    return () => {
      univer.dispose();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return <div ref={hostRef} className={props.className} style={{ height: props.height ?? "60vh" }} />;
}

export default memo(UniverSheetImpl);
