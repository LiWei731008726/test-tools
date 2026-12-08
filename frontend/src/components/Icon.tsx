import React from 'react';

// 统一封装 react-icons 图标渲染，兼容旧版 TypeScript JSX 类型推断
export const Icon = ({ name: IconComp, ...props }: { name: any; [key: string]: any }) => {
  const Comp = IconComp as any;
  return <Comp {...props} />;
};
