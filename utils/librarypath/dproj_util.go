// Package librarypath provides utilities for manipulating Delphi .dproj files.
// This file contains XML manipulation functions for updating library paths.
package librarypath

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/beevik/etree"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

var (
	//nolint:lll // Regex pattern readability is important
	reProjectFile = regexp.MustCompile(`.*` + regexp.QuoteMeta(consts.FileExtensionDproj) + `|.*` + regexp.QuoteMeta(consts.FileExtensionLpi) + `|.*` + regexp.QuoteMeta(consts.FileExtensionLpk) + `$`)
	//nolint:lll // Regex pattern readability is important
	reLazarusFile = regexp.MustCompile(`.*` + regexp.QuoteMeta(consts.FileExtensionLpi) + `|.*` + regexp.QuoteMeta(consts.FileExtensionLpk) + `$`)
	// reBasePlatform matches the per-platform PropertyGroup condition of a
	// .dproj file, e.g. "'$(Base_Win64)'!=''".
	reBasePlatform = regexp.MustCompile(`\$\(Base_([A-Za-z0-9]+)\)`)
	// rePlatformCondition matches the alternate per-platform condition form,
	// e.g. "'$(Platform)'=='Win64'".
	rePlatformCondition = regexp.MustCompile(`'\$\(Platform\)'=='([A-Za-z0-9]+)'`)
)

// platformFromCondition extracts the target platform from a .dproj
// PropertyGroup Condition, e.g. "'$(Base_Win64)'!=”" or
// "'$(Platform)'=='Win64'". It returns "" when the condition is not
// platform-specific (for example the shared "'$(Base)'!=”" group).
func platformFromCondition(condition string) string {
	for _, re := range []*regexp.Regexp{reBasePlatform, rePlatformCondition} {
		if m := re.FindStringSubmatch(condition); m != nil {
			if platform := consts.Platform(m[1]); platform.IsValid() {
				return platform.String()
			}
		}
	}
	return ""
}

// updateDprojLibraryPath updates the library path in the project file.
func updateDprojLibraryPath(pkg *domain.Package) {
	var projectNames = GetProjectNames(pkg)
	for _, projectName := range projectNames {
		if isLazarusFile(projectName) {
			updateOtherUnitFilesProject(projectName)
		} else {
			updateLibraryPathProject(projectName)
		}
	}
}

// isLazarusFile checks if a specific project file is a Lazarus project or package.
func isLazarusFile(filename string) bool {
	lower := strings.ToLower(filename)
	return strings.HasSuffix(lower, consts.FileExtensionLpi) ||
		strings.HasSuffix(lower, consts.FileExtensionLpk)
}

// updateOtherUnitFilesProject updates the other unit files in the project file.
func updateOtherUnitFilesProject(lpiName string) {
	doc := etree.NewDocument()
	info, err := os.Stat(lpiName)
	if os.IsNotExist(err) || info.IsDir() {
		msg.Err("❌ Lazarus project/package file not found.")
		return
	}
	err = doc.ReadFromFile(lpiName)
	if err != nil {
		msg.Err("❌ Error on read lazarus file: %s", err)
		return
	}

	root := doc.Root()

	compilerOptions := root.SelectElement(consts.XMLTagNameCompilerOptions)
	if compilerOptions != nil {
		processCompilerOptions(compilerOptions)
	}

	projectOptions := root.SelectElement(consts.XMLTagNameProjectOptions)
	if projectOptions != nil {
		buildModes := projectOptions.SelectElement(consts.XMLTagNameBuildModes)
		if buildModes != nil {
			for _, item := range buildModes.SelectElements(consts.XMLTagNameItem) {
				attribute := item.SelectAttr(consts.XMLNameAttribute)
				compilerOptions = item.SelectElement(consts.XMLTagNameCompilerOptions)
				if compilerOptions != nil {
					msg.Info("  🔁 Updating %s mode", attribute.Value)
					processCompilerOptions(compilerOptions)
				}
			}
		}
	}

	packageOptions := root.SelectElement("Package")
	if packageOptions != nil {
		compilerOptions = packageOptions.SelectElement(consts.XMLTagNameCompilerOptions)
		if compilerOptions != nil {
			processCompilerOptions(compilerOptions)
		}
	}

	doc.WriteSettings.CanonicalAttrVal = true
	doc.WriteSettings.CanonicalEndTags = false
	doc.WriteSettings.CanonicalText = true

	if err = doc.WriteToFile(lpiName); err != nil {
		msg.Err("❌ Failed to write .lpi file: %v", err)
	}
}

// processCompilerOptions processes the compiler options.
func processCompilerOptions(compilerOptions *etree.Element) {
	searchPaths := compilerOptions.SelectElement(consts.XMLTagNameSearchPaths)
	if searchPaths == nil {
		return
	}
	otherUnitFiles := searchPaths.SelectElement(consts.XMLTagNameOtherUnitFiles)
	if otherUnitFiles == nil {
		otherUnitFiles = createTagOtherUnitFiles(searchPaths)
	}
	value := otherUnitFiles.SelectAttr("Value")
	currentPaths := strings.Split(value.Value, ";")
	currentPaths = GetNewPaths(currentPaths, false, env.GetCurrentDir())
	value.Value = strings.Join(currentPaths, ";")
}

// createTagOtherUnitFiles creates the other unit files tag.
func createTagOtherUnitFiles(node *etree.Element) *etree.Element {
	child := node.CreateElement(consts.XMLTagNameOtherUnitFiles)
	child.CreateAttr("Value", "")
	return child
}

// updateGlobalBrowsingPath updates the global browsing path.
func updateGlobalBrowsingPath(pkg *domain.Package) {
	var projectNames = GetProjectNames(pkg)
	for i, projectName := range projectNames {
		if !isLazarusFile(projectName) {
			updateGlobalBrowsingByProject(projectName, i == 0)
		}
	}
}

// dprojRootPath returns the directory a project file's own paths are relative to.
// dprojName is always an absolute, OS-native path (GetProjectNames builds every entry
// with filepath.Join), so its parent has to be resolved with filepath.Dir. path.Dir
// only understands "/": on Windows it finds no separator in a backslash path and
// answers ".", and on POSIX it answers correctly but the caller then joined that
// absolute result onto the working directory, doubling the path. Both ways the
// project's real directory was lost. Kept in this file, rather than inlined, so the
// Windows-only browsing path caller shares one definition with the .dproj caller.
func dprojRootPath(dprojName string) string {
	return filepath.Dir(dprojName)
}

// updateLibraryPathProject updates the library path in the project file.
func updateLibraryPathProject(dprojName string) {
	doc := etree.NewDocument()
	info, err := os.Stat(dprojName)
	if os.IsNotExist(err) || info.IsDir() {
		msg.Err("❌ .dproj not found.")
		return
	}
	err = doc.ReadFromFile(dprojName)
	if err != nil {
		msg.Err("❌ Error on read dproj: %s", err)
		return
	}
	root := doc.Root()

	childrens := root.FindElements(consts.XMLTagNameProperty)
	for _, children := range childrens {
		attribute := children.SelectAttr(consts.XMLTagNamePropertyAttribute)
		if attribute == nil {
			continue
		}
		child := children.SelectElement(consts.XMLTagNameLibraryPath)
		if attribute.Value == consts.XMLTagNamePropertyAttributeValue {
			if child == nil {
				child = createTagLibraryPath(children)
			}
			processCurrentPath(child, dprojRootPath(dprojName))
			continue
		}
		// Per-platform group (e.g. Condition="'$(Base_Win64)'!=''"): register
		// only the setup directories declared for that platform.
		if platform := platformFromCondition(attribute.Value); platform != "" {
			processPlatformPath(children, child, platform, dprojRootPath(dprojName))
		}
	}

	doc.WriteSettings.CanonicalAttrVal = true
	doc.WriteSettings.CanonicalEndTags = false
	doc.WriteSettings.CanonicalText = true

	if err = doc.WriteToFile(dprojName); err != nil {
		msg.Err("❌ Failed to write .dproj file: %v", err)
	}
}

// createTagLibraryPath creates the library path tag.
func createTagLibraryPath(node *etree.Element) *etree.Element {
	child := node.CreateElement(consts.XMLTagNameLibraryPath)
	return child
}

// GetProjectNames returns the project names.
func GetProjectNames(pkg *domain.Package) []string {
	if len(pkg.Projects) > 0 {
		return getExplicitProjectNames(pkg.Projects)
	}
	return discoverProjectNames()
}

func getExplicitProjectNames(projects []string) []string {
	result := make([]string, 0, len(projects))
	for _, project := range projects {
		if filepath.IsAbs(project) {
			result = append(result, project)
		} else {
			result = append(result, filepath.Join(env.GetCurrentDir(), project))
		}
	}
	return result
}

func discoverProjectNames() []string {
	files, err := os.ReadDir(env.GetCurrentDir())
	if err != nil {
		msg.Err("❌ Failed to read directory: %v", err)
		return nil
	}

	var result []string
	for _, file := range files {
		if reProjectFile.MatchString(file.Name()) {
			result = append(result, filepath.Join(env.GetCurrentDir(), file.Name()))
		}
	}
	return result
}

// isLazarus checks if the project is a Lazarus project.
func isLazarus() bool {
	files, err := os.ReadDir(env.GetCurrentDir())
	if err != nil {
		msg.Debug("⚠️ Failed to check for Lazarus project: %v", err)
		return false
	}

	for _, file := range files {
		matched := reLazarusFile.MatchString(file.Name())
		if matched {
			return true
		}
	}
	return false
}

// processCurrentPath processes the current path.
func processCurrentPath(node *etree.Element, rootPath string) {
	currentPaths := strings.Split(node.Text(), ";")

	currentPaths = GetNewPaths(currentPaths, false, rootPath)

	node.SetText(strings.Join(currentPaths, ";"))
}

// processPlatformPath adds to a per-platform PropertyGroup the setup
// directories declared for that platform, leaving the group untouched when
// no installed dependency declares one. The DCC_UnitSearchPath element is
// only created when there is actually a directory to register.
func processPlatformPath(group *etree.Element, node *etree.Element, platform string, rootPath string) {
	current := ""
	if node != nil {
		current = node.Text()
	}

	newPaths := GetNewPlatformPaths(strings.Split(current, ";"), false, rootPath, platform)
	newText := strings.Join(newPaths, ";")
	if newText == current {
		return
	}

	if node == nil {
		node = createTagLibraryPath(group)
	}
	node.SetText(newText)
}
