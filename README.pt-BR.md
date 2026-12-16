# Boss

![Boss][bossLogo]

[![Go Report Card][goReportBadge]][goReportLink]
[![codecov][codecovBadge]][codecovLink]
[![GitHub release (latest by date)][latestReleaseBadge]](https://github.com/HashLoad/boss/releases/latest)
[![SBOM Badge][sbomBadge]](https://www.pubpascal.dev)
[![GitHub Release Date][releaseDateBadge]](https://github.com/HashLoad/boss/releases)
[![GitHub repo size][repoSizeBadge]](https://github.com/HashLoad/boss/archive/refs/heads/main.zip)
[![GitHub All Releases][totalDownloadsBadge]](https://github.com/HashLoad/boss/releases)
[![GitHub][githubLicenseBadge]](https://github.com/HashLoad/boss/blob/main/LICENSE)
[![GitHub issues][githubIssuesBadge]](https://github.com/HashLoad/boss/issues)
[![GitHub pull requests][githubPullRequestsBadge]](https://github.com/HashLoad/boss/pulls)
[![Ask DeepWiki][deepWikiBadge]](https://deepwiki.com/HashLoad/boss)
[![GitHub contributors][githubContributorsBadge]](https://github.com/HashLoad/boss?tab=readme-ov-file#-code-contributors)
![Github Stars][repoStarsBadge]

> 🌐 **Leia em [English](README.md)**

_Boss_ é um gerenciador de dependências de código aberto inspirado no [npm](https://www.npmjs.com/) para projetos desenvolvidos em _Delphi_ e _Lazarus_.

[![Boss][telegramBadge]][telegramLink]

<!-- getting start with emoji -->

## 🚀 Primeiros passos

Temos um artigo [Primeiros passos](https://medium.com/@matheusarendthunsche/come%C3%A7ando-com-o-boss-72aad9bcc13) para ajudar você a começar com o Boss.

## 📦 Instalação

- Baixe o [setup](https://github.com/hashload/boss/releases)
- Basta digitar `boss` no terminal
- (Opcional) Instale um [complemento Boss para a IDE Delphi](https://github.com/hashload/boss-ide)

Ou você pode seguir os passos abaixo:

- Baixe a versão mais recente do [Boss](https://github.com/hashload/boss/releases)
- Extraia os arquivos para uma pasta
- Adicione a pasta ao path do sistema
- Execute o comando `boss` no terminal

## 📚 Comandos disponíveis

Esta seção documenta todos os comandos suportados pelo Boss CLI, agrupados na mesma ordem em que aparecem em `boss --help`.

---

### 1. Comandos disponíveis (Núcleo Legado)

Estes são os comandos clássicos de gerenciamento de dependências herdados do motor original do Boss.

#### > config
Gerencia as configurações do Boss (por exemplo, caminhos do Delphi, configurações do cliente Git, etc.):
```sh
# Define o cliente Git nativo (recomendado no Windows)
boss config git mode native

# Habilita clonagem rasa para checkout mais rápido das dependências
boss config git shallow true
```

#### > dependencies
Lista todas as dependências do projeto em formato de árvore. Adicione `-v` para mostrar as informações de versão:
```sh
boss dependencies
boss dependencies -v
boss dependencies <package>
```
> Aliases: `dep`, `ls`, `list`, `ll`, `la`, `dependency`

#### > init
Inicializa uma nova configuração mínima de projeto no diretório atual e cria um arquivo `boss.json`:
```sh
boss init
boss init --quiet  # Pula as perguntas interativas
```

#### > install
Instala uma ou mais dependências definidas no arquivo `boss.json` ou adiciona uma nova dependência:
```sh
# Instala as dependências do boss.json
boss install

# Adiciona e instala uma nova dependência
boss install github.com/HashLoad/horse

# Instala em modo silencioso: só erros e um resumo final são exibidos
boss install -q
```
> Aliases: `i`, `add`

Durante a instalação, o Boss mostra uma lista ao vivo das dependências com o status atual de cada uma (Waiting…, Cloning…, Downloading…, Updating…, Installing…, Installed, Skipped, Failed). Ao terminar, ele exibe um resumo de uma linha:
```sh
✅ installed 2 · updated 1 · up to date 1 · failed 0 in 1.2s
```
Dependências que já estão instaladas na versão exigida são ignoradas e contadas como `up to date`. Use `-q` / `--quiet` para ocultar a lista ao vivo e exibir só os erros e esse resumo (um segmento `· warnings N` é adicionado quando há pelo menos um aviso).

As dependências são instaladas em pastas simples dentro de `modules/` — `modules/<nome>`, como no Boss ≤ v3.0.12. Quando duas dependências compartilham o mesmo nome de pasta, ambas voltam a usar o nome completo do repositório, e as pastas instaladas com o nome codificado antigo são renomeadas automaticamente.

#### > logout
Remove as credenciais salvas de um repositório ou registro privado:
```sh
boss logout github.com/username
```

#### > uninstall
Remove uma dependência do projeto atual:
```sh
boss uninstall <dependency>
```
> Aliases: `remove`, `rm`, `r`, `un`, `unlink`

#### > update
Atualiza todas as dependências instaladas para as versões compatíveis mais recentes:
```sh
boss update

# Atualiza em modo silencioso: só erros e um resumo final são exibidos
boss update -q
```
> Aliases: `up`

Como o `install`, ele mostra a lista de progresso ao vivo e exibe o mesmo resumo final; `-q` / `--quiet` oculta a lista.

#### > upgrade
Atualiza o Boss CLI para a versão mais recente:
```sh
boss upgrade
boss upgrade --dev  # Atualiza para a pré-release mais recente
```

#### > version
Mostra a versão do Boss CLI:
```sh
boss version
boss --version
```
> Aliases: `v`

---

### 2. Comandos disponíveis (novos)

Estes comandos adicionam recursos modernos de criação de projetos, compilação e execução de scripts ao Boss.

#### > new
Gera um modelo de projeto Delphi ou Lazarus totalmente estruturado (esqueleto) no diretório atual:
```sh
boss new my_project
boss new my_project --ide lazarus
boss new my_package --type pkg --ide lazarus
```

#### > pkg
Executa operações de manifesto de pacotes Delphi.
* **`pkg spec`**: Cria um arquivo manifesto `pubpascal.json` inicial para o pacote:
  ```sh
  boss pkg spec --id my-package --pkgversion 1.0.0
  ```

#### > run
Executa um script de shell personalizado definido na seção `scripts` do seu arquivo `boss.json`:
```json
{
  "scripts": {
    "build": "msbuild MyProject.dproj /p:Config=Release",
    "clean": "del /s *.dcu"
  }
}
```
```sh
boss run build
boss run clean
```

---

### 3. Comandos disponíveis (pubpascal)

Estes comandos integram seu fluxo de trabalho local de desenvolvimento com o Portal PubPascal.

#### > login
Autentica seu ambiente local no portal PubPascal usando um Personal Access Token (PAT):
```sh
# Autentica usando um personal access token
boss login --token <pat>
```
#### > contribute
Contribua com um pacote de terceiros automatizando a criação de fork e Pull Request.
* **Fork e configuração**: Cria automaticamente um fork do pacote original e configura os remotes git locais (`origin` para o seu fork e `upstream` para o original):
  ```sh
  boss contribute github.com/HashLoad/horse
  ```
* **Enviar Pull Request**: Quando seus commits estiverem prontos, envie as mudanças e crie um Pull Request para o repositório original com um comando:
  ```sh
  boss contribute github.com/HashLoad/horse --pr --title "Fix memory leak" --body "..."
  ```

#### > workspace
Gerencia workspaces PubPascal com vários repositórios localmente.
* **`workspace clone`**: Clona um workspace e todos os seus repositórios membros, fazendo checkout da referência em que cada um está fixado:
  ```sh
  boss workspace clone <workspace-id>
  boss workspace clone <workspace-id> --codename my-branch
  ```
* **`workspace status`**: Mostra o status do Git (ahead/behind/dirty) de todos os repositórios do workspace:
  ```sh
  boss workspace status
  ```
* **`workspace update`**: Avança (fast-forward) cada repositório na sua branch atual:
  ```sh
  boss workspace update
  ```
* **`workspace push`**: Envia as mudanças commitadas de cada repositório que tem uma branch upstream:
  ```sh
  boss workspace push
  ```

---

### 4. Cyber Resilience Act (CRA) e SBOM

Estes comandos nativos ajudam você a alcançar 100% de conformidade com o Cyber Resilience Act (CRA).

#### > cra
Verifica o status de conformidade CRA do seu projeto ou inicializa os arquivos necessários automaticamente.
* **`cra` (Diagnóstico)**: Verifica o projeto local em busca dos sinais obrigatórios de CRA (Política de Segurança, SBOM). Ele sai com status `1` quando falta algum sinal, então pode ser usado como gate de CI:
  ```sh
  boss cra
  ```
* **`cra init` (Assistente)**: Inicia o assistente interativo para gerar a política `SECURITY.md` e o SBOM `sbom.cdx.json`:
  ```sh
  boss cra init
  boss cra init --email security@yourcompany.com  # Modo silencioso/CI
  ```

#### > sbom
Gera um Software Bill of Materials (SBOM) padrão CycloneDX ou SPDX para o seu projeto Delphi:
```sh
# Gera SBOM CycloneDX (saída em ./sbom/<ProjectName>.cdx.json)
boss sbom

# Especifica o arquivo de projeto e o caminho de saída
boss sbom --project ./src/MyProj.dproj --output ./custom-sbom-folder

# Gera em formato SPDX
boss sbom --format spdx
```

---

### 5. Comandos adicionais

#### > cache
Gerencia o cache local do Boss para limpar os módulos baixados e liberar espaço em disco:
```sh
boss config cache rm
```
> Aliases: `purge`, `clean`

#### > completion
Gera o script de autocompletar para o shell especificado (bash, zsh, fish ou powershell):
```sh
boss completion powershell | Out-String | Invoke-Expression
```

---

## Flags globais

* **`-g, --global`**: Usa o ambiente global para a instalação (os pacotes ficam disponíveis em todo o sistema):
  ```sh
  boss install -g <dependency>
  ```
* **`-d, --debug`**: Habilita o modo debug para ver a saída detalhada:
  ```sh
  boss install -d
  ```
* **`-q, --quiet`**: Suprime a saída, exibindo só erros e um resumo final (no `install` e no `update`):
  ```sh
  boss install -q
  boss update --quiet
  ```
  > Nota: no `init` e no `new`, `--quiet` significa outra coisa — "sem fazer perguntas", ou seja, pula as perguntas interativas.
* **`-h, --help`**: Mostra a ajuda de qualquer comando:
  ```sh
  boss --help
  boss install --help
  ```
* **`-v, --version`**: Mostra a versão do CLI:
  ```sh
  boss --version
  ```

## Configuração

### > Versão do Delphi
Configura qual versão do Delphi o Boss deve usar para compilar os pacotes:
```sh
# Lista todas as instalações do Delphi detectadas
boss config delphi list

# Seleciona uma versão do Delphi para usar globalmente
boss config delphi use <index>
boss config delphi use 37.0
boss config delphi use 37.0-Win64
```



## Exemplos

```sh
boss install horse
boss install horse:1.0.0
boss install -g delphi-docker
boss install -g boss-ide
```

## Usando [versionamento semântico](https://semver.org/) para especificar os tipos de atualização que seu pacote pode aceitar

Você pode especificar quais tipos de atualização seu pacote pode aceitar das dependências no arquivo boss.json do seu pacote.

Por exemplo, para especificar intervalos de versão aceitáveis até 1.0.4, use a seguinte sintaxe:

- Releases de patch: 1.0 ou 1.0.x ou ~1.0.4
- Releases menores: 1 ou 1.x ou ^1.0.4
- Releases maiores: \* ou x

## Formato do arquivo boss.json

O arquivo `boss.json` é o manifesto do seu projeto Delphi/Lazarus. Ele contém metadados, dependências, configuração de build e scripts personalizados.

### Estrutura completa

Aqui está um exemplo abrangente mostrando todos os campos disponíveis:

```json
{
  "name": "my-project",
  "description": "A sample Delphi project using Boss",
  "version": "1.0.0",
  "homepage": "https://github.com/myuser/my-project",
  "mainsrc": "src/",
  "browsingpath": "src/;libs/",
  "setup": [
    { "dir": "src/win32", "platforms": ["Win32"] },
    { "dir": "src/win64", "platforms": ["Win64"] }
  ],
  "projects": [
    "MyProject.dproj",
    "MyPackage.dproj"
  ],
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0",
    "github.com/HashLoad/jhonson": "~2.1.0",
    "dataset-serialize": "*"
  },
  "scripts": {
    "build": "msbuild MyProject.dproj /p:Config=Release",
    "test": "MyProject.exe --test",
    "clean": "del /s *.dcu"
  },
  "engines": {
    "compiler": ">=35.0",
    "platforms": ["Win32", "Win64"]
  },
  "toolchain": {
    "compiler": "37.0",
    "platform": "Win64",
    "path": "C:\\Program Files\\Embarcadero\\Studio\\37.0",
    "strict": false
  }
}
```

### Descrição dos campos

#### Campos principais

- **`name`** (obrigatório): Nome do pacote. Deve ser único se for publicar.
  ```json
  "name": "my-awesome-library"
  ```

- **`description`** (opcional): Uma breve descrição do seu projeto.
  ```json
  "description": "REST API framework for Delphi"
  ```

- **`version`** (obrigatório): Versão do pacote seguindo o [versionamento semântico](https://semver.org/).
  ```json
  "version": "1.2.3"
  ```

- **`homepage`** (opcional): Site ou repositório do projeto.
  ```json
  "homepage": "https://github.com/myuser/my-project"
  ```

#### Configuração de código-fonte

- **`mainsrc`** (opcional): Caminho do diretório principal do código-fonte.
  ```json
  "mainsrc": "src/"
  ```

- **`browsingpath`** (opcional): Caminhos adicionais para navegação da IDE (separados por ponto e vírgula).
  ```json
  "browsingpath": "src/;src/controllers/;src/models/"
  ```

- **`setup`** (opcional): Diretórios de código-fonte por plataforma, para pacotes cujos arquivos compilados (por exemplo, `.dcu`) diferem por plataforma mas compartilham os mesmos nomes de arquivo. Cada entrada mapeia um diretório para as plataformas às quais ele se aplica; o Boss registra o diretório no search path só para essas plataformas (o `PropertyGroup` da plataforma no `.dproj` e o search path do compilador para o build dessa plataforma). Diretórios declarados aqui não são adicionados ao search path base compartilhado. Uma entrada sem `platforms` se aplica a todas as plataformas. Pacotes sem `setup` se comportam exatamente como antes.
  ```json
  "setup": [
    { "dir": "src/win32", "platforms": ["Win32"] },
    { "dir": "src/win64", "platforms": ["Win64"] },
    { "dir": "src/android", "platforms": ["Android", "Android64"] }
  ]
  ```

#### Configuração de build

- **`projects`** (opcional): Lista de arquivos de projeto Delphi (`.dproj`) a compilar.
  ```json
  "projects": [
    "MyProject.dproj",
    "MyLibrary.dproj"
  ]
  ```

  **Nota:** Se não for especificado, o Boss não vai compilar o pacote, mas continuará gerenciando as dependências.

#### Dependências

- **`dependencies`** (opcional): Mapa de dependências do pacote com restrições de versão.
  ```json
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0",
    "dataset-serialize": "~2.1.0",
    "jhonson": "*"
  }
  ```

  Formatos de versão suportados:
  - Versão exata: `"1.0.0"`
  - Caret (atualizações menores): `"^1.0.0"` (permite 1.x.x, mas não 2.x.x)
  - Tilde (atualizações de patch): `"~1.0.0"` (permite 1.0.x, mas não 1.1.x)
  - Curinga (qualquer): `"*"` ou `"x"`
  - Intervalo: `">=1.0.0 <2.0.0"`

#### Scripts personalizados

- **`scripts`** (opcional): Comandos personalizados que você pode executar com `boss run <nome-do-script>`.
  ```json
  "scripts": {
    "build": "msbuild MyProject.dproj /p:Config=Release",
    "test": "dunitx-console.exe MyProject.exe",
    "clean": "del /s *.dcu *.exe",
    "deploy": "xcopy /s /y bin\\*.exe deploy\\"
  }
  ```

  Execute com:
  ```sh
  boss run build
  boss run test
  ```

#### Requisitos de engine

- **`engines`** (opcional): Especifica os requisitos mínimos de compilador/plataforma.
  ```json
  "engines": {
    "compiler": ">=35.0",
    "platforms": ["Win32", "Win64", "Linux64"]
  }
  ```

  - `compiler`: Versão mínima do compilador
  - `platforms`: Plataformas-alvo suportadas

#### Configuração de toolchain

- **`toolchain`** (opcional): Especifica o toolchain exato a ser usado neste projeto.
  ```json
  "toolchain": {
    "compiler": "37.0",
    "platform": "Win64",
    "path": "C:\\Program Files\\Embarcadero\\Studio\\37.0",
    "strict": true
  }
  ```

  - `compiler`: Versão exigida do compilador
  - `platform`: Plataforma-alvo ("Win32", "Win64", "Linux64", etc.)
  - `path`: Caminho explícito para o compilador (opcional)
  - `strict`: Se `true`, falha se a versão exata não for encontrada (padrão: `false`)

### boss.json mínimo (formato clássico)

Um `boss.json` básico e clássico mostrando que o Boss continua totalmente compatível com versões anteriores e funciona de imediato só com as definições de dependências:

```json
{
  "name": "my-project",
  "version": "1.0.0",
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0"
  }
}
```

### Criando um novo boss.json

Use `boss init` para criar um novo `boss.json` interativamente:

```sh
boss init
```

Ou use o modo silencioso para os padrões:

```sh
boss init -q
```

### Exemplo: pacote de biblioteca

```json
{
  "name": "my-delphi-library",
  "description": "Utilities for Delphi applications",
  "version": "2.1.0",
  "homepage": "https://github.com/myuser/my-library",
  "mainsrc": "src/",
  "projects": [
    "MyLibrary.dproj"
  ],
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0"
  }
}
```

### Exemplo: pacote de aplicação

```json
{
  "name": "my-app",
  "description": "My awesome Delphi application",
  "version": "1.0.0",
  "projects": [
    "MyApp.dproj"
  ],
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0"
  },
  "scripts": {
    "build": "msbuild MyApp.dproj /p:Config=Release",
    "run": "bin\\MyApp.exe",
    "test": "dunitx-console.exe bin\\MyAppTests.exe"
  },
  "toolchain": {
    "compiler": "37.0",
    "platform": "Win32"
  }
}
```


## 💻 Contribuidores de código

![GitHub Contributors Image](https://contrib.rocks/image?repo=Hashload/boss)

[githubContributorsBadge]: https://img.shields.io/github/contributors/hashload/boss
[ciBadge]: https://github.com/hashload/boss/actions/workflows/ci.yml/badge.svg
[ciLink]: https://github.com/hashload/boss/actions/workflows/ci.yml
[codecovBadge]: https://codecov.io/gh/hashload/boss/branch/main/graph/badge.svg
[codecovLink]: https://codecov.io/gh/hashload/boss
[goReportBadge]: https://goreportcard.com/badge/github.com/hashload/boss
[goReportLink]: https://goreportcard.com/report/github.com/hashload/boss
[bossLogo]: ./assets/png/sized/boss-logo-128px.png
[latestReleaseBadge]: https://img.shields.io/github/v/release/hashload/boss
[releaseDateBadge]: https://img.shields.io/github/release-date/hashload/boss
[repoSizeBadge]: https://img.shields.io/github/repo-size/hashload/boss
[totalDownloadsBadge]: https://img.shields.io/github/downloads/hashload/boss/total
[githubLicenseBadge]: https://img.shields.io/github/license/hashload/boss
[githubIssuesBadge]: https://img.shields.io/github/issues/hashload/boss
[githubPullRequestsBadge]: https://img.shields.io/github/issues-pr/hashload/boss
[deepWikiBadge]: https://img.shields.io/badge/Ask%20DeepWiki-DeepWiki-blue
[telegramBadge]: https://img.shields.io/badge/telegram-join%20channel-7289DA?style=flat-square
[telegramLink]: https://t.me/hashload
[repoStarsBadge]: https://img.shields.io/github/stars/hashload/boss?style=social
[sbomBadge]: https://img.shields.io/badge/SBOM-compliant-brightgreen
