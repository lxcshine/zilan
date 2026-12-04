# 静态抓取路径：不安装任何浏览器（render 渲染默认不启用）。
# requirements.txt 通过相对路径 ../Scrapling-main 安装本地源码，
# 因此构建上下文必须是 E:\Zilan（scraper 的上级目录），例如：
#   docker build -f scraper/Dockerfile -t zilan-scraper .
FROM python:3.12-slim

# 默认使用清华 pip 源，可在构建时覆盖：--build-arg PIP_INDEX_URL=...
ARG PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple
ENV PIP_INDEX_URL=${PIP_INDEX_URL} \
    PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1

WORKDIR /app

# requirements.txt 中的 ../Scrapling-main 相对它自身解析为 /Scrapling-main
COPY Scrapling-main /Scrapling-main
COPY scraper/requirements.txt /app/requirements.txt
RUN pip install --no-cache-dir -r /app/requirements.txt

# 安装依赖后再拷贝业务代码，充分利用构建缓存
COPY scraper/app.py scraper/extractor.py /app/

EXPOSE 8000
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000"]