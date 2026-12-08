package proto

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"grpc-workbench/internal/db"

	"github.com/golang/protobuf/jsonpb"
	"github.com/golang/protobuf/protoc-gen-go/descriptor"
	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/desc/protoparse"
	"github.com/jhump/protoreflect/dynamic"
)

// ImportProtoProject handles decoding, decompressing, and compiling proto files
func ImportProtoProject(projectName string, fileName string, fileDataB64 string, projectsDir string) (*db.ProtoProject, []db.RPCMethod, error) {
	// Decode base64 data
	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode base64 file data: %w", err)
	}

	// Generate a unique project folder name
	hasher := sha256.New()
	hasher.Write([]byte(projectName))
	hasher.Write(data)
	// Add random bytes to guarantee uniqueness on updates or multiple imports
	randBytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, randBytes); err == nil {
		hasher.Write(randBytes)
	}
	hashStr := hex.EncodeToString(hasher.Sum(nil))[:12]
	projectDir := filepath.Join(projectsDir, fmt.Sprintf("%s_%s", projectName, hashStr))

	if err := os.MkdirAll(projectDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create project directory: %w", err)
	}

	// Determine upload file type and decompress or save
	lowerName := strings.ToLower(fileName)
	var sourceType string

	if strings.HasSuffix(lowerName, ".zip") {
		sourceType = "zip"
		if err := extractZip(data, projectDir); err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to unzip archive: %w", err)
		}
	} else if strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz") {
		sourceType = "tar.gz"
		if err := extractTarGz(data, projectDir); err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to extract tar.gz: %w", err)
		}
	} else if strings.HasSuffix(lowerName, ".tar") {
		sourceType = "tar"
		if err := extractTar(data, projectDir); err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to extract tar: %w", err)
		}
	} else if strings.HasSuffix(lowerName, ".proto") {
		sourceType = "single"
		destPath := filepath.Join(projectDir, fileName)
		if err := os.WriteFile(destPath, data, 0644); err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to save proto file: %w", err)
		}
	} else {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("unsupported file extension: %s", fileName)
	}

	// Discover and parse proto files
	protoFiles, err := findProtoFiles(projectDir)
	if err != nil {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("failed to scan for proto files: %w", err)
	}

	if len(protoFiles) == 0 {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("no .proto files found in the upload")
	}

	// Prepare paths relative to the project root directory for all proto files
	relProtoFiles := make([]string, len(protoFiles))
	for i, f := range protoFiles {
		rel, err := filepath.Rel(projectDir, f)
		if err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to compute relative path: %w", err)
		}
		// protoparse expects forward slashes for imports/filenames
		relProtoFiles[i] = filepath.ToSlash(rel)
	}

	parser := protoparse.Parser{
		ImportPaths:      getAllSearchDirs(projectDir),
		InferImportPaths: true,
		Accessor:         fileAccessor,
	}

	fds, err := parser.ParseFiles(relProtoFiles...)
	if err != nil {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("proto parsing failed: %w", err)
	}

	// Extract Services & Methods
	var methods []db.RPCMethod
	for _, fd := range fds {
		pkgName := fd.GetPackage()
		for _, sd := range fd.GetServices() {
			sName := sd.GetName()
			for _, md := range sd.GetMethods() {
				methods = append(methods, db.RPCMethod{
					PackageName:     pkgName,
					ServiceName:     sName,
					MethodName:      md.GetName(),
					RequestType:     md.GetInputType().GetFullyQualifiedName(),
					ResponseType:    md.GetOutputType().GetFullyQualifiedName(),
					ClientStreaming: md.IsClientStreaming(),
					ServerStreaming: md.IsServerStreaming(),
				})
			}
		}
	}

	if len(methods) == 0 {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("no interface (.proto files defining services) found in the upload")
	}

	project := &db.ProtoProject{
		Name:       projectName,
		SourceType: sourceType,
		RootPath:   filepath.ToSlash(projectDir),
	}

	return project, methods, nil
}

// ProtoSourceFile 表示存储在内存或数据库中的单个 .proto 源码文件
type ProtoSourceFile struct {
	RelativePath string
	Content      string
	ContentHash  string
	HasService   bool
}

type descriptorCacheKey struct {
	versionID   int64
	fingerprint string
}

var (
	descriptorCacheMu sync.RWMutex
	descriptorCache   = make(map[descriptorCacheKey][]*desc.FileDescriptor)
)

func buildFilesFingerprint(files []ProtoSourceFile) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.RelativePath)
		b.WriteByte(':')
		if f.ContentHash != "" {
			b.WriteString(f.ContentHash)
		} else {
			b.WriteString(ComputeSHA256([]byte(f.Content)))
		}
		b.WriteByte(';')
	}
	return ComputeSHA256([]byte(b.String()))
}

// InvalidateVersionCache 清除指定版本在内存中的 Proto 描述符缓存
func InvalidateVersionCache(versionID int64) {
	if versionID <= 0 {
		return
	}
	descriptorCacheMu.Lock()
	for k := range descriptorCache {
		if k.versionID == versionID {
			delete(descriptorCache, k)
		}
	}
	descriptorCacheMu.Unlock()
}

// ComputeSHA256 计算字节切片的 SHA-256 十六进制摘要
func ComputeSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HasServiceDefinitionContent 判断给定的 .proto 源码内容是否包含 service 定义
func HasServiceDefinitionContent(content string) bool {
	cleaned := removeCommentsAndStrings(content)
	return serviceRegex.MatchString(cleaned)
}

func normalizeProtoPath(p string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	cleaned = path.Clean("/" + cleaned)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

// ExtractProtoFilesFromUpload 从上传的单文件或归档字节流中在内存中提取全部 .proto 文件及可选的预设样例 JSON，不写入本地磁盘
func ExtractProtoFilesFromUpload(fileName string, data []byte) (string, []ProtoSourceFile, string, error) {
	lowerName := strings.ToLower(fileName)
	var sourceType string
	var files []ProtoSourceFile
	var examplesJSON string

	collectFile := func(relPath string, contentBytes []byte) {
		norm := normalizeProtoPath(relPath)
		if norm == "" {
			return
		}
		base := path.Base(norm)
		if base == "_request_examples.json" && examplesJSON == "" {
			examplesJSON = string(contentBytes)
			return
		}
		if strings.HasSuffix(strings.ToLower(norm), ".proto") {
			contentStr := string(contentBytes)
			files = append(files, ProtoSourceFile{
				RelativePath: norm,
				Content:      contentStr,
				ContentHash:  ComputeSHA256(contentBytes),
				HasService:   HasServiceDefinitionContent(contentStr),
			})
		}
	}

	if strings.HasSuffix(lowerName, ".zip") {
		sourceType = "zip"
		reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", nil, "", fmt.Errorf("failed to unzip archive: %w", err)
		}
		for _, file := range reader.File {
			if file.FileInfo().IsDir() {
				continue
			}
			cleanPath := filepath.Clean(file.Name)
			if strings.HasPrefix(cleanPath, "..") || strings.HasPrefix(cleanPath, "/") || filepath.IsAbs(cleanPath) {
				continue
			}
			rc, err := file.Open()
			if err != nil {
				return "", nil, "", fmt.Errorf("failed to read zip entry %s: %w", file.Name, err)
			}
			contentBytes, readErr := io.ReadAll(rc)
			rc.Close()
			if readErr != nil {
				return "", nil, "", fmt.Errorf("failed to extract zip entry %s: %w", file.Name, readErr)
			}
			collectFile(file.Name, contentBytes)
		}
	} else if strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz") {
		sourceType = "tar.gz"
		gzReader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return "", nil, "", fmt.Errorf("failed to open tar.gz archive: %w", err)
		}
		defer gzReader.Close()
		if err := extractTarStreamToMemory(gzReader, collectFile); err != nil {
			return "", nil, "", fmt.Errorf("failed to extract tar.gz: %w", err)
		}
	} else if strings.HasSuffix(lowerName, ".tar") {
		sourceType = "tar"
		if err := extractTarStreamToMemory(bytes.NewReader(data), collectFile); err != nil {
			return "", nil, "", fmt.Errorf("failed to extract tar: %w", err)
		}
	} else if strings.HasSuffix(lowerName, ".proto") {
		sourceType = "single"
		collectFile(filepath.Base(fileName), data)
	} else {
		return "", nil, "", fmt.Errorf("unsupported file extension: %s", fileName)
	}

	if len(files) == 0 {
		return "", nil, "", fmt.Errorf("no .proto files found in the upload")
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelativePath < files[j].RelativePath
	})
	return sourceType, files, examplesJSON, nil
}

func extractTarStreamToMemory(r io.Reader, collect func(relPath string, data []byte)) error {
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		cleanPath := filepath.Clean(header.Name)
		if strings.HasPrefix(cleanPath, "..") || strings.HasPrefix(cleanPath, "/") || filepath.IsAbs(cleanPath) {
			continue
		}
		if header.Typeflag == tar.TypeReg {
			contentBytes, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			collect(header.Name, contentBytes)
		}
	}
	return nil
}

// ReadProtoFilesFromDirectory 从本地目录读取所有 .proto 文件到内存（跳过隐藏目录和 node_modules）
func ReadProtoFilesFromDirectory(srcDir string, keepBaseDir bool) ([]ProtoSourceFile, string, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return nil, "", fmt.Errorf("failed to access directory %s: %w", srcDir, err)
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("path %s is not a directory", srcDir)
	}

	baseName := filepath.Base(srcDir)
	var files []ProtoSourceFile
	var examplesJSON string

	err = filepath.Walk(srcDir, func(p string, fi os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if fi.IsDir() {
			if p != srcDir && (strings.HasPrefix(fi.Name(), ".") || fi.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if keepBaseDir && baseName != "" && baseName != "." {
			relSlash = path.Join(baseName, relSlash)
		}
		relSlash = normalizeProtoPath(relSlash)

		if fi.Name() == "_request_examples.json" && examplesJSON == "" {
			if data, readErr := os.ReadFile(p); readErr == nil {
				examplesJSON = string(data)
			}
			return nil
		}

		if strings.HasSuffix(strings.ToLower(fi.Name()), ".proto") {
			data, readErr := os.ReadFile(p)
			if readErr != nil {
				return readErr
			}
			contentStr := string(data)
			files = append(files, ProtoSourceFile{
				RelativePath: relSlash,
				Content:      contentStr,
				ContentHash:  ComputeSHA256(data),
				HasService:   HasServiceDefinitionContent(contentStr),
			})
		}
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to scan directory: %w", err)
	}

	if len(files) == 0 {
		return nil, "", fmt.Errorf("no .proto files found in the directory")
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelativePath < files[j].RelativePath
	})
	return files, examplesJSON, nil
}

// ParseProtoFilesFromMemory 在纯内存中解析 .proto 源码集合并提取服务方法列表
func ParseProtoFilesFromMemory(files []ProtoSourceFile) ([]*desc.FileDescriptor, []db.RPCMethod, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("no proto files provided")
	}

	fileMap := make(map[string]string, len(files))
	dirSet := make(map[string]bool)
	dirSet["."] = true
	allPaths := make([]string, 0, len(files))
	servicePaths := make([]string, 0, len(files))

	for _, f := range files {
		norm := normalizeProtoPath(f.RelativePath)
		if norm == "" {
			continue
		}
		fileMap[norm] = f.Content
		allPaths = append(allPaths, norm)
		if f.HasService || HasServiceDefinitionContent(f.Content) {
			servicePaths = append(servicePaths, norm)
		}

		// 收集所有层级父目录作为 ImportPaths，兼容相对 import
		dir := path.Dir(norm)
		for dir != "." && dir != "" && dir != "/" {
			dirSet[dir] = true
			dir = path.Dir(dir)
		}
	}

	if len(allPaths) == 0 {
		return nil, nil, fmt.Errorf("no valid proto files found")
	}

	importPaths := make([]string, 0, len(dirSet))
	for d := range dirSet {
		importPaths = append(importPaths, d)
	}
	sort.Strings(importPaths)

	memAccessor := func(filename string) (io.ReadCloser, error) {
		norm := normalizeProtoPath(filename)
		if content, ok := fileMap[norm]; ok {
			return io.NopCloser(strings.NewReader(content)), nil
		}
		// 返回 os.ErrNotExist 以便 protoparse 回退查找内置 well-known proto
		return nil, os.ErrNotExist
	}

	parser := protoparse.Parser{
		ImportPaths:      importPaths,
		InferImportPaths: true,
		Accessor:         memAccessor,
	}

	fds, err := parser.ParseFiles(allPaths...)
	if err != nil && len(servicePaths) > 0 && len(servicePaths) < len(allPaths) {
		// 若全量入口因不同 import 根路径导致重复符号冲突，回退为仅以 service 文件为入口按需解析
		if svcFds, svcErr := parser.ParseFiles(servicePaths...); svcErr == nil {
			fds = svcFds
			err = nil
		}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("proto parsing failed: %w", err)
	}

	var methods []db.RPCMethod
	for _, fd := range fds {
		pkgName := fd.GetPackage()
		for _, sd := range fd.GetServices() {
			sName := sd.GetName()
			for _, md := range sd.GetMethods() {
				methods = append(methods, db.RPCMethod{
					PackageName:     pkgName,
					ServiceName:     sName,
					MethodName:      md.GetName(),
					RequestType:     md.GetInputType().GetFullyQualifiedName(),
					ResponseType:    md.GetOutputType().GetFullyQualifiedName(),
					ClientStreaming: md.IsClientStreaming(),
					ServerStreaming: md.IsServerStreaming(),
				})
			}
		}
	}

	if len(methods) == 0 {
		return nil, nil, fmt.Errorf("no interface (.proto files defining services) found in the upload")
	}

	return fds, methods, nil
}

// GetMethodDescriptorFromFiles 从内存源码（带 versionID + 内容指纹缓存）查找指定 gRPC 方法描述
func GetMethodDescriptorFromFiles(versionID int64, files []ProtoSourceFile, packageName, serviceName, methodName string) (*desc.MethodDescriptor, error) {
	fingerprint := buildFilesFingerprint(files)
	cacheKey := descriptorCacheKey{versionID: versionID, fingerprint: fingerprint}

	var fds []*desc.FileDescriptor
	if versionID > 0 && fingerprint != "" {
		descriptorCacheMu.RLock()
		cached, ok := descriptorCache[cacheKey]
		descriptorCacheMu.RUnlock()
		if ok {
			fds = cached
		}
	}

	if fds == nil {
		parsed, _, err := ParseProtoFilesFromMemory(files)
		if err != nil {
			return nil, err
		}
		fds = parsed
		if versionID > 0 && fingerprint != "" {
			descriptorCacheMu.Lock()
			descriptorCache[cacheKey] = fds
			descriptorCacheMu.Unlock()
		}
	}

	return findMethodInDescriptors(fds, packageName, serviceName, methodName)
}

// GenerateRequestTemplateFromFiles 基于内存 .proto 文件生成默认 JSON 请求模板
func GenerateRequestTemplateFromFiles(versionID int64, files []ProtoSourceFile, packageName, serviceName, methodName string) (string, error) {
	md, err := GetMethodDescriptorFromFiles(versionID, files, packageName, serviceName, methodName)
	if err != nil {
		return "", err
	}
	return generateRequestTemplateFromDescriptor(md)
}

func findMethodInDescriptors(fds []*desc.FileDescriptor, packageName, serviceName, methodName string) (*desc.MethodDescriptor, error) {
	var fullServiceName string
	if packageName != "" {
		fullServiceName = packageName + "." + serviceName
	} else {
		fullServiceName = serviceName
	}

	for _, fd := range fds {
		for _, sd := range fd.GetServices() {
			sdName := sd.GetName()
			sdFullName := sd.GetFullyQualifiedName()
			if strings.EqualFold(sdName, serviceName) ||
				strings.EqualFold(sdFullName, fullServiceName) ||
				strings.EqualFold(sdFullName, "."+fullServiceName) ||
				strings.HasSuffix(strings.ToLower(sdFullName), strings.ToLower("."+serviceName)) {
				for _, md := range sd.GetMethods() {
					if strings.EqualFold(md.GetName(), methodName) {
						return md, nil
					}
				}
			}
		}
	}

	return nil, fmt.Errorf("method %s/%s.%s not found", packageName, serviceName, methodName)
}

func generateRequestTemplateFromDescriptor(md *desc.MethodDescriptor) (string, error) {
	inputType := md.GetInputType()
	msg := dynamic.NewMessage(inputType)
	initializeMessageFields(msg, 1)

	marshaler := &jsonpb.Marshaler{
		EmitDefaults: true,
		Indent:       "  ",
	}

	var buf bytes.Buffer
	if err := marshaler.Marshal(&buf, msg); err != nil {
		return "", fmt.Errorf("failed to marshal JSON template: %w", err)
	}
	return buf.String(), nil
}

func findProtoFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(strings.ToLower(info.Name()), ".proto") {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func extractZip(data []byte, destDir string) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}

	for _, file := range reader.File {
		// Prevent Zip Slip vulnerability
		cleanPath := filepath.Clean(file.Name)
		if strings.HasPrefix(cleanPath, "..") || strings.HasPrefix(cleanPath, "/") {
			continue
		}

		path := filepath.Join(destDir, file.Name)
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(path, file.Mode()); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}

		destFile, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, file.Mode())
		if err != nil {
			return err
		}

		srcFile, err := file.Open()
		if err != nil {
			destFile.Close()
			return err
		}

		_, err = io.Copy(destFile, srcFile)
		destFile.Close()
		srcFile.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractTarGz(data []byte, destDir string) error {
	gzipReader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gzipReader.Close()

	return extractTarReader(gzipReader, destDir)
}

func extractTar(data []byte, destDir string) error {
	return extractTarReader(bytes.NewReader(data), destDir)
}

func extractTarReader(r io.Reader, destDir string) error {
	tarReader := tar.NewReader(r)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		// Prevent Directory Traversal
		cleanPath := filepath.Clean(header.Name)
		if strings.HasPrefix(cleanPath, "..") || strings.HasPrefix(cleanPath, "/") {
			continue
		}

		path := filepath.Join(destDir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, os.FileMode(header.Mode)); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}

			destFile, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return err
			}

			_, err = io.Copy(destFile, tarReader)
			destFile.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func getAllSearchDirs(projectDir string) []string {
	dirsSet := make(map[string]bool)
	dirsSet[projectDir] = true
	_ = filepath.Walk(projectDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			dirsSet[path] = true
		}
		return nil
	})
	dirs := make([]string, 0, len(dirsSet))
	for d := range dirsSet {
		dirs = append(dirs, d)
	}
	return dirs
}

func fileAccessor(filename string) (io.ReadCloser, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// GetMethodDescriptor finds the descriptor for a method in a project
func GetMethodDescriptor(projectDir string, packageName, serviceName, methodName string) (*desc.MethodDescriptor, error) {
	protoFiles, err := findProtoFiles(projectDir)
	if err != nil {
		return nil, fmt.Errorf("failed to scan for proto files: %w", err)
	}

	relProtoFiles := make([]string, len(protoFiles))
	for i, f := range protoFiles {
		rel, err := filepath.Rel(projectDir, f)
		if err != nil {
			return nil, fmt.Errorf("failed to compute relative path: %w", err)
		}
		relProtoFiles[i] = filepath.ToSlash(rel)
	}

	parser := protoparse.Parser{
		ImportPaths:      getAllSearchDirs(projectDir),
		InferImportPaths: true,
		Accessor:         fileAccessor,
	}

	fds, err := parser.ParseFiles(relProtoFiles...)
	if err != nil {
		return nil, fmt.Errorf("proto parsing failed: %w", err)
	}

	var fullServiceName string
	if packageName != "" {
		fullServiceName = packageName + "." + serviceName
	} else {
		fullServiceName = serviceName
	}

	for _, fd := range fds {
		for _, sd := range fd.GetServices() {
			sdName := sd.GetName()
			sdFullName := sd.GetFullyQualifiedName()
			if strings.EqualFold(sdName, serviceName) ||
				strings.EqualFold(sdFullName, fullServiceName) ||
				strings.EqualFold(sdFullName, "."+fullServiceName) ||
				strings.HasSuffix(strings.ToLower(sdFullName), strings.ToLower("."+serviceName)) {
				for _, md := range sd.GetMethods() {
					if strings.EqualFold(md.GetName(), methodName) {
						return md, nil
					}
				}
			}
		}
	}

	return nil, fmt.Errorf("method %s/%s.%s not found", packageName, serviceName, methodName)
}

// GenerateRequestTemplate generates a default JSON skeleton for a method
func GenerateRequestTemplate(projectDir string, packageName, serviceName, methodName string) (string, error) {
	md, err := GetMethodDescriptor(projectDir, packageName, serviceName, methodName)
	if err != nil {
		return "", err
	}

	inputType := md.GetInputType()
	msg := dynamic.NewMessage(inputType)
	initializeMessageFields(msg, 1)

	// Marshal with EmitDefaults: true to show primitive defaults, and Indented
	marshaler := &jsonpb.Marshaler{
		EmitDefaults: true,
		Indent:       "  ",
	}

	var buf bytes.Buffer
	err = marshaler.Marshal(&buf, msg)
	if err != nil {
		return "", fmt.Errorf("failed to marshal JSON template: %w", err)
	}

	return buf.String(), nil
}

func initializeMessageFields(msg *dynamic.Message, depth int) {
	if depth > 5 { // Avoid infinite recursion
		return
	}

	for _, fd := range msg.GetMessageDescriptor().GetFields() {
		if fd.IsMap() {
			continue
		} else if fd.IsRepeated() {
			if fd.GetType() == descriptor.FieldDescriptorProto_TYPE_MESSAGE {
				subMsg := dynamic.NewMessage(fd.GetMessageType())
				initializeMessageFields(subMsg, depth+1)
				msg.AddRepeatedField(fd, subMsg)
			} else {
				val := getDefaultFieldValue(fd)
				if val != nil {
					msg.AddRepeatedField(fd, val)
				}
			}
		} else if fd.GetType() == descriptor.FieldDescriptorProto_TYPE_MESSAGE {
			subMsg := dynamic.NewMessage(fd.GetMessageType())
			initializeMessageFields(subMsg, depth+1)
			msg.SetField(fd, subMsg)
		} else {
			val := getDefaultFieldValue(fd)
			if val != nil {
				msg.SetField(fd, val)
			}
		}
	}
}

func getDefaultFieldValue(fd *desc.FieldDescriptor) interface{} {
	switch fd.GetType() {
	case descriptor.FieldDescriptorProto_TYPE_STRING:
		return ""
	case descriptor.FieldDescriptorProto_TYPE_BOOL:
		return false
	case descriptor.FieldDescriptorProto_TYPE_BYTES:
		return []byte{}
	case descriptor.FieldDescriptorProto_TYPE_ENUM:
		vals := fd.GetEnumType().GetValues()
		if len(vals) > 0 {
			return vals[0].GetNumber()
		}
		return int32(0)
	case descriptor.FieldDescriptorProto_TYPE_INT32, descriptor.FieldDescriptorProto_TYPE_SINT32, descriptor.FieldDescriptorProto_TYPE_SFIXED32:
		return int32(0)
	case descriptor.FieldDescriptorProto_TYPE_INT64, descriptor.FieldDescriptorProto_TYPE_SINT64, descriptor.FieldDescriptorProto_TYPE_SFIXED64:
		return int64(0)
	case descriptor.FieldDescriptorProto_TYPE_UINT32, descriptor.FieldDescriptorProto_TYPE_FIXED32:
		return uint32(0)
	case descriptor.FieldDescriptorProto_TYPE_UINT64, descriptor.FieldDescriptorProto_TYPE_FIXED64:
		return uint64(0)
	case descriptor.FieldDescriptorProto_TYPE_FLOAT:
		return float32(0)
	case descriptor.FieldDescriptorProto_TYPE_DOUBLE:
		return float64(0)
	default:
		return nil
	}
}

var serviceRegex = regexp.MustCompile(`(?s)\bservice\s+[a-zA-Z_]`)

// HasServiceDefinition scans a .proto file and returns true if it contains a service definition.
func HasServiceDefinition(path string) bool {
	content, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	cleaned := removeCommentsAndStrings(string(content))
	return serviceRegex.MatchString(cleaned)
}

func removeCommentsAndStrings(s string) string {
	var builder strings.Builder
	runes := []rune(s)
	n := len(runes)
	inLineComment := false
	inBlockComment := false
	inString := false
	var stringChar rune

	for i := 0; i < n; i++ {
		r := runes[i]
		if inLineComment {
			if r == '\n' {
				inLineComment = false
				builder.WriteRune(r)
			}
			continue
		}
		if inBlockComment {
			if r == '*' && i+1 < n && runes[i+1] == '/' {
				inBlockComment = false
				i++ // skip '/'
			}
			continue
		}
		if inString {
			if r == stringChar {
				// Escape check
				escaped := false
				if i > 0 && runes[i-1] == '\\' {
					backslashes := 0
					for k := i - 1; k >= 0 && runes[k] == '\\'; k-- {
						backslashes++
					}
					if backslashes%2 == 1 {
						escaped = true
					}
				}
				if !escaped {
					inString = false
				}
			}
			continue
		}

		// Check for comment start
		if r == '/' && i+1 < n {
			if runes[i+1] == '/' {
				inLineComment = true
				i++
				continue
			} else if runes[i+1] == '*' {
				inBlockComment = true
				i++
				continue
			}
		}

		// Check for string start
		if r == '"' || r == '\'' {
			inString = true
			stringChar = r
			continue
		}

		builder.WriteRune(r)
	}
	return builder.String()
}

// ImportProtoProjectFromDirectory imports a proto project from a local directory path by copying its files
func ImportProtoProjectFromDirectory(projectName string, srcDir string, projectsDir string) (*db.ProtoProject, []db.RPCMethod, error) {
	// Generate a unique project folder name
	hasher := sha256.New()
	hasher.Write([]byte(projectName))
	hasher.Write([]byte(srcDir))
	// Add random bytes to guarantee uniqueness on updates or multiple imports
	randBytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, randBytes); err == nil {
		hasher.Write(randBytes)
	}
	hashStr := hex.EncodeToString(hasher.Sum(nil))[:12]
	projectDir := filepath.Join(projectsDir, fmt.Sprintf("%s_%s", projectName, hashStr))

	if err := os.MkdirAll(projectDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create project directory: %w", err)
	}

	// Copy all files from srcDir to projectDir/baseName
	baseName := filepath.Base(srcDir)
	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		// Skip hidden folders like .git
		if info.IsDir() && (strings.HasPrefix(info.Name(), ".") || info.Name() == "node_modules") {
			return filepath.SkipDir
		}

		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		destPath := filepath.Join(projectDir, baseName, rel)
		if info.IsDir() {
			return os.MkdirAll(destPath, 0755)
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return err
		}

		// Read file
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destPath, data, info.Mode())
	})
	if err != nil {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("failed to copy directory files: %w", err)
	}

	// Discover and parse proto files
	protoFiles, err := findProtoFiles(projectDir)
	if err != nil {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("failed to scan for proto files: %w", err)
	}

	if len(protoFiles) == 0 {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("no .proto files found in the directory")
	}

	// Filter to only include files that contain 'service' definitions (interfaces)
	var interfaceProtoFiles []string
	for _, f := range protoFiles {
		if HasServiceDefinition(f) {
			interfaceProtoFiles = append(interfaceProtoFiles, f)
		}
	}

	if len(interfaceProtoFiles) == 0 {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("no interface (.proto files defining services) found in the directory")
	}

	// Prepare paths relative to the project root directory
	relProtoFiles := make([]string, len(interfaceProtoFiles))
	for i, f := range interfaceProtoFiles {
		rel, err := filepath.Rel(projectDir, f)
		if err != nil {
			os.RemoveAll(projectDir)
			return nil, nil, fmt.Errorf("failed to compute relative path: %w", err)
		}
		// protoparse expects forward slashes for imports/filenames
		relProtoFiles[i] = filepath.ToSlash(rel)
	}

	parser := protoparse.Parser{
		ImportPaths: []string{projectDir, filepath.Join(projectDir, baseName)},
	}

	fds, err := parser.ParseFiles(relProtoFiles...)
	if err != nil {
		os.RemoveAll(projectDir)
		return nil, nil, fmt.Errorf("proto parsing failed: %w", err)
	}

	// Extract Services & Methods
	var methods []db.RPCMethod
	for _, fd := range fds {
		pkgName := fd.GetPackage()
		for _, sd := range fd.GetServices() {
			sName := sd.GetName()
			for _, md := range sd.GetMethods() {
				methods = append(methods, db.RPCMethod{
					PackageName:     pkgName,
					ServiceName:     sName,
					MethodName:      md.GetName(),
					RequestType:     md.GetInputType().GetFullyQualifiedName(),
					ResponseType:    md.GetOutputType().GetFullyQualifiedName(),
					ClientStreaming: md.IsClientStreaming(),
					ServerStreaming: md.IsServerStreaming(),
				})
			}
		}
	}

	project := &db.ProtoProject{
		Name:       projectName,
		SourceType: "local_dir",
		RootPath:   filepath.ToSlash(projectDir),
	}

	return project, methods, nil
}

