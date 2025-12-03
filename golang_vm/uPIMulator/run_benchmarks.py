#!/usr/bin/env python3
"""
uPimulator Benchmark Runner Script

This script runs the uPimulator with various parameters, including looping through
all available benchmarks with specific data_prep_params for each benchmark.
"""

import os
import sys
import subprocess
import json
from pathlib import Path
from typing import Dict, List, Optional, Tuple


class BenchmarkRunner:
    def __init__(self, upimulator_path: str, benchmark_dir: str, root_dir: str):
        self.upimulator_path = upimulator_path
        self.benchmark_dir = benchmark_dir
        self.root_dir = root_dir
        # Default data_prep_params for each benchmark
        # These can be customized based on specific benchmark requirements

        ### for 64 DPUs
        self.benchmark_params = {
            "BS": "32768",
            "GEMV": "8192", 
            "HST-L": "131072",
            "RED": "524288",
            "SEL": "524288",
            "UNI": "524288",
            "VA": "524288"
        }

    def run_single_benchmark(self, benchmark: str, data_prep_params: str) -> Tuple[bool, str]:
        # 在运行benchmark前创建bin目录
        bin_dir = os.path.abspath(os.path.join(os.path.dirname(self.root_dir), "bin"))
        try:
            os.makedirs(bin_dir, exist_ok=True)
            print(f"Created bin directory: {bin_dir}")
        except Exception as e:
            print(f"[Warning] Failed to create bin directory: {e}")
        
        cmd = [self.upimulator_path, "--benchmark", benchmark, 
               "--data_prep_params", data_prep_params]
        
        print(f"Running: {' '.join(cmd)}")
        
        try:
            result = subprocess.run(cmd, capture_output=True, text=True)
            success = result.returncode == 0
            output = result.stdout + result.stderr

            # 将bin目录复制到run2048_log/benchmark_name
            try:
                run_log_dir = os.path.abspath(os.path.join(os.path.dirname(self.root_dir), "RefreshLogs", benchmark))
                os.makedirs(run_log_dir, exist_ok=True)
                if os.path.exists(bin_dir):
                    import shutil
                    # 先清空目标目录（防止旧文件残留）
                    for f in os.listdir(run_log_dir):
                        fp = os.path.join(run_log_dir, f)
                        if os.path.isdir(fp):
                            shutil.rmtree(fp)
                        else:
                            os.remove(fp)
                    shutil.copytree(bin_dir, os.path.join(run_log_dir, "bin"))
                    print(f"Copied bin directory to: {os.path.join(run_log_dir, 'bin')}")
                    
                    # 复制完成后删除bin目录
                    shutil.rmtree(bin_dir)
                    print(f"Deleted bin directory: {bin_dir}")
            except Exception as e:
                print(f"[Warning] Failed to copy/delete bin directory for {benchmark}: {e}")

            return success, output
        except subprocess.TimeoutExpired:
            return False, "Command timed out after 5 minutes"
        except Exception as e:
            return False, f"Error running benchmark: {str(e)}"

    def run_benchmark_loop(self, benchmarks: List[str] = None, 
                          output_file: str = None) -> None:
        if benchmarks is None:
            # 总是运行self.benchmark_params中的所有benchmark
            benchmarks = list(self.benchmark_params.keys())
        
        print(f"Running benchmarks: {benchmarks}")
        
        results = []
        
        for benchmark in benchmarks:
            if benchmark not in self.benchmark_params:
                print(f"Warning: No data_prep_params configured for {benchmark}, using default")
                data_prep_params = "65536"
            else:
                data_prep_params = str(self.benchmark_params[benchmark])
            
            # Run with default parameters
            success, output = self.run_single_benchmark(benchmark, data_prep_params)
            
            result = {
                "benchmark": benchmark,
                "data_prep_params": data_prep_params,
                "success": success,
                "output": output
            }
            results.append(result)
            
            if success:
                print(f"✓ {benchmark} completed successfully")
            else:
                print(f"✗ {benchmark} failed")
                print(output)
        
        # Save results if output file specified
        if output_file:
            with open(output_file, 'w') as f:
                json.dump(results, f, indent=2)
            print(f"Results saved to {output_file}")
        
        # Print summary
        successful = sum(1 for r in results if r["success"])
        total = len(results)
        print(f"\nSummary: {successful}/{total} benchmarks completed successfully")

    def run_all_benchmarks(self, output_file: str = None) -> None:
        """Run all available benchmarks with default parameters."""
        benchmarks = list(self.benchmark_params.keys())
        self.run_benchmark_loop(benchmarks=benchmarks, output_file=output_file)


def main():
    # 简化的配置
    upimulator_path = "./build/uPIMulator"
    root_dir = "./"
    benchmark_dir = "./benchmark"
    
    # 初始化runner
    runner = BenchmarkRunner(upimulator_path, benchmark_dir, root_dir)
    
    # 检查uPimulator是否存在
    if not os.path.exists(upimulator_path):
        print(f"Error: uPimulator not found at {upimulator_path}")
        print("Please make sure to build the uPimulator first.")
        sys.exit(1)
    
    # 显示将要运行的benchmark
    print("Will run the following benchmarks:")
    for benchmark in runner.benchmark_params.keys():
        params = runner.benchmark_params.get(benchmark, "65536")
        print(f"  {benchmark}: data_prep_params={params}")
    
    print(f"\nStarting benchmark runs...")
    
    # 运行所有benchmark
    runner.run_all_benchmarks()


if __name__ == "__main__":
    main() 