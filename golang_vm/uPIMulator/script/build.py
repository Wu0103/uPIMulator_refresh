import os
import shutil
import subprocess


if __name__ == "__main__":
    script_dirpath = os.path.dirname(__file__)

    build_dirpath = os.path.join(script_dirpath, "..", "build")
    src_dirpath = os.path.join(script_dirpath, "..", "src")

    if os.path.exists(build_dirpath):
        shutil.rmtree(build_dirpath)
    os.makedirs(build_dirpath)

    binary_filepath = os.path.join(build_dirpath, "uPIMulator")

    # Build Go binary
    subprocess.run(["go", "build", "-C", src_dirpath, "-o", binary_filepath])
    
    # Pre-compile benchmarks using Docker (only on management node)
    print("Pre-compiling benchmarks...")
    subprocess.run([
        "docker", "run", "--privileged", "--rm", "-v",
        os.path.join(script_dirpath, "..") + ":/root/uPIMulator",
        "bongjoonhyun/upimulator",
        "python3", "/root/uPIMulator/benchmark/build.py",
        "--num_dpus", "64", "--num_tasklets", "16"
    ])
    
    # Pre-compile SDK using Docker (only on management node)
    print("Pre-compiling SDK...")
    subprocess.run([
        "docker", "run", "--privileged", "--rm", "-v",
        os.path.join(script_dirpath, "..") + ":/root/uPIMulator",
        "bongjoonhyun/upimulator",
        "python3", "/root/uPIMulator/sdk/build.py",
        "--num_tasklets", "16"
    ])
    
    print("Build completed successfully!")
