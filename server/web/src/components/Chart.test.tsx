import { describe, expect, it, vi } from 'vitest';
import { render } from '@testing-library/react';

const setOption = vi.fn();
const resize = vi.fn();
const dispose = vi.fn();
let clickHandler: ((params: { dataIndex: number }) => void) | undefined;
const on = vi.fn((event: string, cb: (params: { dataIndex: number }) => void) => {
  if (event === 'click') clickHandler = cb;
});
const init = vi.fn((..._args: unknown[]) => ({ setOption, resize, dispose, on }));

vi.mock('echarts/core', () => ({
  init: (...args: unknown[]) => init(...args),
  use: vi.fn(),
}));
vi.mock('echarts/charts', () => ({ BarChart: {}, LineChart: {}, HeatmapChart: {}, PieChart: {} }));
vi.mock('echarts/components', () => ({ GridComponent: {}, TooltipComponent: {}, CalendarComponent: {}, VisualMapComponent: {}, LegendComponent: {} }));
vi.mock('echarts/renderers', () => ({ SVGRenderer: {} }));

import Chart from './Chart';

describe('Chart lifecycle', () => {
  it('initializes ECharts once and updates options and click handler without disposing', () => {
    const firstClick = vi.fn();
    const secondClick = vi.fn();
    const { rerender, unmount } = render(
      <Chart option={{ series: [{ type: 'bar', data: [1] }] }} label="测试图" onClick={firstClick} />,
    );
    expect(init).toHaveBeenCalledTimes(1);
    expect(setOption).toHaveBeenCalledTimes(1);
    expect(setOption).toHaveBeenLastCalledWith({ series: [{ type: 'bar', data: [1] }] }, true);

    clickHandler?.({ dataIndex: 0 });
    expect(firstClick).toHaveBeenCalledWith(0);

    rerender(
      <Chart option={{ series: [{ type: 'bar', data: [2, 3] }] }} label="测试图" onClick={secondClick} />,
    );
    expect(init).toHaveBeenCalledTimes(1);
    expect(dispose).not.toHaveBeenCalled();
    expect(setOption).toHaveBeenCalledTimes(2);
    expect(setOption).toHaveBeenLastCalledWith({ series: [{ type: 'bar', data: [2, 3] }] }, true);

    clickHandler?.({ dataIndex: 1 });
    expect(secondClick).toHaveBeenCalledWith(1);
    expect(firstClick).toHaveBeenCalledTimes(1);

    unmount();
    expect(dispose).toHaveBeenCalledTimes(1);
  });
});
