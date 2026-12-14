<?php

namespace tests\php;

/**
 * usleep 的参数错误抛出 PHP 异常，正数等待与 time.Sleep 相同。
 */

function usleep_expect(string $label, callable $fn, string $class): void
{
    try {
        $fn();
        Log::fatal($label . ' 未抛出异常');
    } catch (\Throwable $e) {
        $message = $e->getMessage();
        if (strpos($message, 'panic') !== false) {
            Log::fatal($label . ' 发生 panic: ' . $message);
        }
        if (!is_a($e, $class)) {
            Log::fatal($label . ' 异常类型不符: ' . get_class($e) . ' ' . $message);
        }
    }
}

usleep_expect('负数', fn () => usleep(-1), \ValueError::class);
usleep_expect('缺参', fn () => usleep(), \ArgumentCountError::class);
usleep_expect('多参', fn () => usleep(0, 1), \ArgumentCountError::class);
usleep_expect('数组', fn () => usleep([1]), \TypeError::class);
usleep_expect('null', fn () => usleep(null), \TypeError::class);

if (usleep(0) !== null) {
    Log::fatal('usleep(0) 应返回 null');
}

$start = microtime(true);
if (usleep(20000) !== null) {
    Log::fatal('usleep(20000) 应返回 null');
}
$elapsed = microtime(true) - $start;
if ($elapsed < 0.01) {
    Log::fatal('usleep(20000) 等待过短: ' . $elapsed);
}

if (usleep(1500.9) !== null) {
    Log::fatal('usleep 应接受可转换的 float');
}

Log::info('usleep 测试通过');
